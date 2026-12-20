package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type assistant struct {
	endpoint, model, key string
	client               *http.Client
	pending              chan struct{}
}

func registerAssistant(api *mux.Router, auth utils.ProjectAuthorizer) {
	endpoint := os.Getenv("SUPERMOCK_AI_RESPONSES_URL")
	if endpoint == "" {
		endpoint = "https://api.openai.com/v1/responses"
	}
	a := &assistant{endpoint: endpoint, model: os.Getenv("SUPERMOCK_AI_MODEL"), key: os.Getenv("SUPERMOCK_AI_API_KEY"),
		client: &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, pending: make(chan struct{}, 4)}
	api.Handle("/{scope:projects|mock-apis}/{project_id}/assistant", utils.ProjectAccess(auth, a)).Methods("POST", "OPTIONS")
}

type assistantInput struct {
	Task   string `json:"task"`
	Prompt string `json:"prompt"`
}
type mockDraft struct {
	Name       string `json:"name"`
	Path       string `json:"path,omitempty"`
	Method     string `json:"method,omitempty"`
	Status     int    `json:"status,omitempty"`
	Body       string `json:"body"`
	Request    string `json:"request,omitempty"`
	Identifier string `json:"identifier,omitempty"`
}

var draftPath = regexp.MustCompile(`^/(?:[A-Za-z0-9._~-]+/)*[A-Za-z0-9._~-]+$`)
var draftMethod = regexp.MustCompile(`^(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)$`)
var draftID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

func (d mockDraft) valid(task string) bool {
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 160 || len(d.Body) > 64<<10 {
		return false
	}
	if task == "csv" {
		table, err := models.ParseCSVTable(d.Body)
		return err == nil && len(table.Rows) > 0 && models.ValidCSVSourceName(d.Name) && d.Path == "" && d.Method == "" && d.Status == 0 && d.Request == "" && d.Identifier == ""
	}
	if !draftPath.MatchString(d.Path) || len(d.Path) > 512 || strings.Contains(d.Path+"/", "/./") || strings.Contains(d.Path+"/", "/../") || !json.Valid([]byte(d.Body)) {
		return false
	}
	if task == "collection" {
		var input, out map[string]json.RawMessage
		return d.Method == "" && d.Status == 0 && draftID.MatchString(d.Identifier) && json.Unmarshal([]byte(d.Request), &input) == nil && input != nil && json.Unmarshal([]byte(d.Body), &out) == nil && out[d.Identifier] != nil
	}
	return task == "stub" && draftMethod.MatchString(d.Method) && d.Status >= 200 && d.Status <= 599 && d.Request == "" && d.Identifier == ""
}

func (a *assistant) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	u, err := url.Parse(a.endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Fragment != "" || a.key == "" || a.model == "" {
		http.Error(w, "assistant not configured", 503)
		return
	}
	var input assistantInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || strings.TrimSpace(input.Prompt) == "" || len(input.Prompt) > 16000 || input.Task != "stub" && input.Task != "collection" && input.Task != "csv" {
		http.Error(w, "invalid draft request", 400)
		return
	}
	select {
	case a.pending <- struct{}{}:
		defer func() { <-a.pending }()
	default:
		http.Error(w, "assistant busy", 429)
		return
	}
	draft, ok := a.generate(r.Context(), input)
	if !ok {
		http.Error(w, "could not produce a valid draft", 502)
		return
	}
	writeJSON(w, draft)
}

// Only the user's visible prompt leaves the project. No tools, automatic
// project lookup, repository writes or model-selected URLs are available.
func (a *assistant) generate(ctx context.Context, in assistantInput) (mockDraft, bool) {
	var d mockDraft
	fields := []string{"name", "body"}
	instruction := "Produce one mock draft. Use synthetic data only. Never emit code, templates or credentials. "
	switch in.Task {
	case "stub":
		fields = append(fields, "method", "path", "status")
		instruction += "Use a literal URL path starting with /, an uppercase HTTP method, status 200-599 and a response body encoded as JSON text."
	case "collection":
		fields = append(fields, "path", "request", "identifier")
		instruction += "For a stateful CRUD collection, return a literal collection path, a sample POST request and a matching resource response body (both JSON object strings). identifier is the key of the generated ID in the response."
	case "csv":
		instruction += "Return a CSV source. name is a short ASCII identifier. body is CSV text with a unique header row and at least one data row."
	}
	props := map[string]any{}
	for _, field := range fields {
		kind := "string"
		if field == "status" {
			kind = "integer"
		}
		props[field] = map[string]string{"type": kind}
	}
	schema := map[string]any{"type": "object", "properties": props, "required": fields, "additionalProperties": false}
	format := map[string]any{"type": "json_schema", "name": "mock_draft", "strict": true, "schema": schema}
	payload, _ := json.Marshal(map[string]any{"model": a.model, "store": false, "instructions": instruction, "input": in.Prompt, "max_output_tokens": 4096, "text": map[string]any{"format": format}})
	req, err := http.NewRequestWithContext(ctx, "POST", a.endpoint, bytes.NewReader(payload))
	if err != nil {
		return d, false
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.key)
	resp, err := a.client.Do(req)
	if err != nil {
		return d, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return d, false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (512<<10)+1))
	var result struct {
		Status string
		Output []struct {
			Type    string
			Content []struct{ Type, Text string }
		}
	}
	if err != nil || len(data) > 512<<10 || json.Unmarshal(data, &result) != nil || result.Status != "completed" {
		return d, false
	}
	var answer string
	for _, item := range result.Output {
		if item.Type != "message" {
			continue
		}
		for _, part := range item.Content {
			if part.Type != "output_text" || answer != "" {
				return d, false
			}
			answer = part.Text
		}
	}
	dec := json.NewDecoder(strings.NewReader(answer))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || !d.valid(in.Task) {
		return mockDraft{}, false
	}
	return d, true
}
