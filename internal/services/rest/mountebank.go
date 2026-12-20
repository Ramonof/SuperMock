package rest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mountebank"
	"github.com/gorilla/mux"
)

const mbImportLimit = 5 << 20

type mbImposter struct {
	Protocol         string          `json:"protocol,omitempty"`
	Name             string          `json:"name,omitempty"`
	Port             int             `json:"port,omitempty"`
	RecordRequests   bool            `json:"recordRequests,omitempty"`
	AllowCORS        bool            `json:"allowCORS,omitempty"`
	Stubs            []mbStub        `json:"stubs"`
	DefaultResponse  mbResponse      `json:"defaultResponse,omitempty"`
	Links            json.RawMessage `json:"_links,omitempty"`
	Requests         json.RawMessage `json:"requests,omitempty"`
	NumberOfRequests int             `json:"numberOfRequests,omitempty"`
}
type mbStub struct {
	Predicates []json.RawMessage `json:"predicates,omitempty"`
	Responses  []mbResponseEntry `json:"responses,omitempty"`
	Matches    json.RawMessage   `json:"matches,omitempty"`
	Links      json.RawMessage   `json:"_links,omitempty"`
}
type mbResponseEntry struct {
	Is              *mbResponse  `json:"is,omitempty"`
	Repeat          *int         `json:"repeat,omitempty"`
	Behaviors       []mbBehavior `json:"behaviors,omitempty"`
	LegacyBehaviors *mbBehavior  `json:"_behaviors,omitempty"`
}

type mbBehavior struct {
	Wait   *int             `json:"wait,omitempty"`
	Copy   *mountebank.Copy `json:"copy,omitempty"`
	Lookup *mbLookup        `json:"lookup,omitempty"`
}

func (r mbResponseEntry) behaviors() (*int, []mountebank.Copy, error) {
	behaviors := r.Behaviors
	if r.LegacyBehaviors != nil {
		if behaviors != nil {
			return nil, nil, errors.New("use either behaviors or _behaviors")
		}
		behaviors = []mbBehavior{*r.LegacyBehaviors}
	}
	var delay *int
	var copies []mountebank.Copy
	total := 0
	for _, b := range behaviors {
		if b.Lookup != nil {
			if b.Wait != nil || b.Copy != nil {
				return nil, nil, errors.New("lookup must be a separate behavior")
			}
			rule, err := b.Lookup.rule()
			if err != nil {
				return nil, nil, err
			}
			copies = append(copies, rule)
			continue
		}
		if (b.Copy == nil) == (b.Wait == nil) || b.Copy != nil && b.Copy.Lookup != nil {
			return nil, nil, errors.New("expected exactly one wait, copy or lookup per behavior")
		}
		if b.Copy != nil {
			copies = append(copies, *b.Copy)
			continue
		}
		if *b.Wait < 0 || *b.Wait > models.MaxResponseDelayMS-total {
			return nil, nil, fmt.Errorf("expected fixed wait values totalling at most %d milliseconds", models.MaxResponseDelayMS)
		}
		total += *b.Wait
		delay = &total
	}
	return delay, copies, nil
}

type mbResponse struct {
	StatusCode json.RawMessage  `json:"statusCode,omitempty"`
	Headers    *responseHeaders `json:"headers,omitempty"`
	Body       json.RawMessage  `json:"body,omitempty"`
	Mode       string           `json:"_mode,omitempty"`
}

func decodeMB(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(into)
}

func (service *Rest) ImportMountebank(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mbImportLimit))
	if err != nil {
		contractReadError(w, err)
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params["imposter"]) > 1 {
		http.Error(w, "invalid imposter selection", 400)
		return
	}
	index := 0
	if params.Has("imposter") {
		index, err = strconv.Atoi(params.Get("imposter"))
		if err != nil || index < 1 {
			http.Error(w, "invalid imposter number", 400)
			return
		}
	}
	imp, err := parseMB(raw, index)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	stubs, err := imp.convert(project)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	service.saveImportedStubs(w, r, stubs)
}

// An omitted index (zero) is unambiguous only for a single imposter.
func parseMB(raw []byte, index int) (mbImposter, error) {
	var imp mbImposter
	var envelope map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if !uniquePattern(dec, 0) || json.Unmarshal(raw, &envelope) != nil || envelope == nil {
		return imp, errors.New("expected a Mountebank document with unique keys")
	}
	items := []json.RawMessage{raw}
	if bundle, ok := envelope["imposters"]; ok {
		if envelope["protocol"] != nil || envelope["stubs"] != nil {
			return imp, errors.New("cannot combine an imposter and an imposters array")
		}
		if json.Unmarshal(bundle, &items) != nil || len(items) == 0 {
			return imp, errors.New("imposters must be a nonempty array")
		}
	}
	if index == 0 {
		if len(items) > 1 {
			return imp, errors.New("select one imposter by number with ?imposter=1 or CLI --imposter 1")
		}
		index = 1
	}
	if index < 1 || index > len(items) {
		return imp, errors.New("invalid imposter number")
	}
	if err := decodeMB(items[index-1], &imp); err != nil {
		return imp, fmt.Errorf("invalid or unsupported imposter: %w", err)
	}
	return imp, nil
}

func (imp mbImposter) convert(project int) ([]models.RestStub, error) {
	if imp.Protocol != "http" && imp.Protocol != "https" {
		return nil, errors.New("expected an HTTP or HTTPS imposter")
	}
	if imp.Stubs == nil {
		return nil, errors.New("expected an imposter with a stubs array")
	}
	label := imp.Name
	if label == "" {
		label = fmt.Sprintf("Mountebank %s %d", imp.Protocol, imp.Port)
	}
	var stubs []models.RestStub
	// One imposter becomes one project's routes. Preserve first-match order.
	fallbackNeeded := true
	remaining := 32 << 20
	for i, entry := range imp.Stubs {
		priority := int32(i + 1)
		s := models.RestStub{ProjectId: project, Method: "ANY", Path: anyURL, Name: fmt.Sprintf("%s #%d", label, i+1), Priority: &priority, QueryParams: "{}", ResponseSequence: "[]"}
		if err := entry.applyPredicates(&s); err != nil {
			return nil, fmt.Errorf("stub %d: %w", i+1, err)
		}
		if err := entry.applyResponses(&s, imp.DefaultResponse, &remaining); err != nil {
			return nil, fmt.Errorf("stub %d: %w", i+1, err)
		}
		if err := validateRestStub(s); err != nil {
			return nil, fmt.Errorf("stub %d: %w", i+1, err)
		}
		if len(entry.Predicates) == 0 {
			fallbackNeeded = false
		}
		stubs = append(stubs, s)
	}
	if fallbackNeeded {
		priority := int32(2147483647)
		s := models.RestStub{ProjectId: project, Method: "ANY", Path: anyURL, Name: label + " default", Priority: &priority, QueryParams: "{}", ResponseSequence: "[]"}
		step, err := (mbResponse{}).step(imp.DefaultResponse, false)
		if err != nil {
			return nil, err
		}
		s = step.Apply(s)
		s.ResponseSequence = "[]"
		if err := validateRestStub(s); err != nil {
			return nil, err
		}
		stubs = append(stubs, s)
	}
	// This is response behavior, including for the default response.
	// A separate OPTIONS route would bypass predicates and response cycles.
	if imp.AllowCORS {
		for i := range stubs {
			if stubs[i].RequestConditions == nil {
				stubs[i].RequestConditions = &models.RequestConditions{}
			}
			stubs[i].RequestConditions.MountebankCORS = true
		}
	}
	return stubs, nil
}

func (response mbResponse) step(defaults mbResponse, copying bool) (models.ResponseStep, error) {
	status := 200
	for _, raw := range []json.RawMessage{defaults.StatusCode, response.StatusCode} {
		if len(raw) > 0 && json.Unmarshal(raw, &status) != nil {
			return models.ResponseStep{}, errors.New("expected a numeric HTTP status")
		}
	}
	if status < 200 || status > 599 {
		return models.ResponseStep{}, errors.New("expected a final HTTP status")
	}
	fields := response.Headers
	if fields == nil {
		fields = defaults.Headers
	}
	headers := responseHeaders{}
	if fields != nil {
		for key, values := range *fields {
			// Header names can contain case-sensitive copy tokens.
			canonical := http.CanonicalHeaderKey(key)
			if !copying || protectedMBHeader(canonical) {
				key = canonical
			}
			headers[key] = values
		}
	}
	if _, hasConnection := headers["Connection"]; !hasConnection {
		headers["Connection"] = []string{"close"}
	}
	raw := response.Body
	if raw == nil || string(raw) == `""` || string(raw) == "null" {
		raw = defaults.Body
	}
	mode := response.Mode
	if mode == "" {
		mode = defaults.Mode
	}
	body, kind := "", "text"
	if len(raw) > 0 && string(raw) != "null" {
		if raw[0] == '"' {
			if err := json.Unmarshal(raw, &body); err != nil {
				return models.ResponseStep{}, err
			}
		} else if raw[0] == '{' || raw[0] == '[' {
			if mode == "binary" {
				return models.ResponseStep{}, errors.New("binary response requires base64 text")
			}
			var formatted bytes.Buffer
			if err := json.Indent(&formatted, raw, "", "    "); err != nil {
				return models.ResponseStep{}, err
			}
			body, kind = formatted.String(), "json"
		} else {
			return models.ResponseStep{}, errors.New("response body must be a string or JSON object or array")
		}
	}
	switch mode {
	case "", "text":
	case "binary":
		kind = "base64"
	default:
		return models.ResponseStep{}, errors.New("unsupported response _mode")
	}
	// Dynamic bodies only have a byte length after the copy rules run.
	if _, hasLength := headers["Content-Length"]; hasLength && !copying {
		n := len(body)
		if kind == "base64" {
			decoded, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				return models.ResponseStep{}, errors.New("invalid binary response body")
			}
			n = len(decoded)
		}
		headers["Content-Length"] = []string{strconv.Itoa(n)}
	}
	h, _ := json.Marshal(headers)
	return models.ResponseStep{Status: status, Type: kind, Body: &body, Headers: string(h)}, nil
}

func (entry mbStub) applyResponses(stub *models.RestStub, defaults mbResponse, remaining *int) error {
	if len(entry.Responses) == 0 {
		return errors.New("expected at least one is response")
	}
	var steps []models.ResponseStep
	for _, r := range entry.Responses {
		if r.Is == nil {
			return errors.New("expected an is response")
		}
		step, err := r.step(defaults)
		if err != nil {
			return err
		}
		if step.Delay == nil && len(steps) > 0 && steps[0].Delay != nil && *steps[0].Delay > 0 {
			// A later response without wait must not inherit the first response's delay.
			step.Delay = new(int)
		}
		repeat := 1
		if r.Repeat != nil {
			repeat = *r.Repeat
		}
		if repeat < 1 {
			return errors.New("repeat must be positive")
		}
		if len(entry.Responses) == 1 {
			repeat = 1
		}
		cost := len(*step.Body) + len(step.Headers) + 160
		if repeat > *remaining/cost {
			return errors.New("expanded response sequences exceed 32 MiB")
		}
		*remaining -= repeat * cost
		for i := 0; i < repeat; i++ {
			steps = append(steps, step)
		}
	}
	*stub = steps[0].Apply(*stub)
	stub.ResponseSequence = "[]"
	if len(steps) > 1 {
		data, err := json.Marshal(steps)
		if err != nil {
			return err
		}
		stub.ResponseSequence = string(data)
	}
	return nil
}

func (entry mbStub) applyPredicates(stub *models.RestStub) error {
	native := *stub
	if err := entry.applyNativePredicates(&native); err == nil {
		*stub = native
		return nil
	}
	rules, err := mountebank.Compile(entry.Predicates)
	if err != nil {
		return err
	}
	stub.RequestConditions = &models.RequestConditions{Mountebank: rules}
	return nil
}

// Convert supported predicates to native request matchers so the editor and
// routing diagnostics use the same rules as manually created stubs.
func (entry mbStub) applyNativePredicates(stub *models.RestStub) error {
	cond := models.RequestConditions{}
	for _, raw := range entry.Predicates {
		var p map[string]json.RawMessage
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		sensitive := false
		if flag, ok := p["caseSensitive"]; ok {
			if string(flag) != "false" && string(flag) != "true" {
				return errors.New("caseSensitive must be boolean")
			}
			sensitive = string(flag) == "true"
			delete(p, "caseSensitive")
		}
		if len(p) != 1 {
			return errors.New("expected a single Mountebank predicate operator")
		}
		for op, rawFields := range p {
			switch op {
			case "equals", "contains", "startsWith", "endsWith", "matches":
			default:
				return fmt.Errorf("unsupported predicate %q", op)
			}
			var fields map[string]json.RawMessage
			if json.Unmarshal(rawFields, &fields) != nil || len(fields) == 0 {
				return errors.New("expected predicate fields")
			}
			for field, v := range fields {
				if err := applyMBField(stub, &cond, field, op, v, sensitive); err != nil {
					return err
				}
			}
		}
	}
	if cond.Count() > 0 {
		// Apply the standard header-name validation before compiling the batch.
		if _, err := models.NewRequestConditions(cond.Headers, nil, nil); err != nil {
			return err
		}
		stub.RequestConditions = &cond
	}
	return nil
}

func applyMBField(stub *models.RestStub, cond *models.RequestConditions, field, op string, v json.RawMessage, sensitive bool) error {
	switch field {
	case "method":
		var method string
		if op != "equals" || json.Unmarshal(v, &method) != nil || method == "" || strings.EqualFold(method, "ANY") || stub.Method != "ANY" || (sensitive && method != strings.ToUpper(method)) {
			return errors.New("expected one equals predicate for method")
		}
		stub.Method = strings.ToUpper(method)
	case "path":
		var path *string
		if json.Unmarshal(v, &path) != nil || path == nil || (*path == "" && op != "matches") || cond.URL != nil {
			return errors.New("expected a single string path predicate")
		}
		pattern, err := mbPattern(op, *path, sensitive)
		if err != nil {
			return err
		}
		rule, err := models.NewURLPattern(pattern, true)
		if err != nil {
			return err
		}
		cond.URL = rule
	case "headers", "query", "form":
		return mbNamedFields(cond, field, op, v, sensitive)
	case "body":
		pat, err := mbMatcher(op, v, sensitive)
		if err != nil {
			return err
		}
		var matcher models.BodyMatcher
		if err = json.Unmarshal(pat, &matcher); err != nil {
			return err
		}
		cond.BodyPatterns = append(cond.BodyPatterns, matcher)
	default:
		return fmt.Errorf("unsupported request field %q", field)
	}
	return nil
}

func mbNamedFields(cond *models.RequestConditions, field, op string, v json.RawMessage, sensitive bool) error {
	var fields map[string]json.RawMessage
	if json.Unmarshal(v, &fields) != nil || len(fields) == 0 {
		return errors.New("expected named predicate fields")
	}
	target := &cond.Headers
	if field == "query" {
		target = &cond.QueryParameters
	}
	if field == "form" {
		target = &cond.FormParameters
	}
	if !sensitive && field == "query" {
		target = &cond.FoldedQueryParameters
	}
	if !sensitive && field == "form" {
		target = &cond.FoldedFormParameters
	}
	if *target == nil {
		*target = make(map[string]models.StringMatcher)
	}
	for name, value := range fields {
		key := name
		if field == "headers" {
			key = http.CanonicalHeaderKey(name)
		}
		if _, already := (*target)[key]; already {
			return fmt.Errorf("repeated predicate on %s %q", field, name)
		}
		pat, err := mbMatcher(op, value, sensitive)
		if err != nil {
			return err
		}
		var matcher models.StringMatcher
		if err = json.Unmarshal(pat, &matcher); err != nil {
			return err
		}
		(*target)[key] = matcher
	}
	return nil
}

func mbPattern(op, text string, sensitive bool) (string, error) {
	if op == "matches" {
		return mountebank.SearchPattern(text, sensitive)
	}
	pattern := regexp.QuoteMeta(text)
	if op == "contains" || op == "endsWith" {
		pattern = ".*" + pattern
	}
	if op == "contains" || op == "startsWith" {
		pattern += ".*"
	}
	if !sensitive {
		return "(?is)" + pattern, nil
	}
	return "(?s)" + pattern, nil
}

func mbMatcher(op string, raw json.RawMessage, sensitive bool) ([]byte, error) {
	value, err := mountebank.PredicateText(op, raw)
	if err != nil {
		return nil, err
	}
	if value == "" {
		if op == "equals" {
			return []byte(`{"or":[{"absent":true},{"equalTo":""}]}`), nil
		}
		return []byte(`{"or":[{"absent":true},{"matches":"(?s).*"}]}`), nil
	}
	if op == "equals" {
		return json.Marshal(models.StringMatcher{EqualTo: &value, CaseInsensitive: !sensitive})
	}
	pattern, err := mbPattern(op, value, sensitive)
	if err != nil {
		return nil, err
	}
	matcher := models.StringMatcher{Matches: &pattern}
	// Mountebank tests absent fields as the empty string.
	if op == "matches" {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, err
		}
		if re.MatchString("") {
			yes := true
			matcher = models.StringMatcher{Or: []models.StringMatcher{{Absent: &yes}, matcher}}
		}
	}
	return json.Marshal(matcher)
}
