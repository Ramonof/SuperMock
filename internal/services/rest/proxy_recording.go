package rest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/recording"
	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type proxyRecordingStore interface {
	ProxyRecording(context.Context, int) (models.ProxyRecording, error)
	StartProxyRecording(context.Context, int, string, string, string) (models.ProxyRecording, error)
	StopProxyRecording(context.Context, int, int64) error
}

func recordingOrigins() map[string]bool {
	return configuredOrigins(os.Getenv("SUPERMOCK_RECORDING_ORIGINS"))
}

func configuredOrigins(list string) map[string]bool {
	origins := make(map[string]bool)
	for _, raw := range strings.Split(list, ",") {
		u, err := url.Parse(strings.TrimSpace(raw))
		if err == nil && validRecordingURL(u) && (u.Path == "/" || u.Path == "") {
			origins[recordingOrigin(u)] = true
		}
	}
	return origins
}

func recordingOrigin(u *url.URL) string {
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

func validRecordingURL(u *url.URL) bool {
	return (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && !strings.Contains(u.Path, "\\")
}

func (s *Rest) ManageProxyRecording(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(proxyRecordingStore)
	if !ok {
		http.Error(w, "recording unavailable", 503)
		return
	}
	var session models.ProxyRecording
	switch r.Method {
	case http.MethodGet:
		session, err = store.ProxyRecording(r.Context(), project)
	case http.MethodPost:
		var input struct {
			Target          string           `json:"target"`
			DuplicatePolicy recording.Policy `json:"duplicatePolicy"`
			Rules           json.RawMessage  `json:"stubTemplateTransformationRules"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192+65536))
		d.DisallowUnknownFields()
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a target URL", 400)
			return
		}
		if input.DuplicatePolicy != "" && !input.DuplicatePolicy.Valid() {
			http.Error(w, "invalid duplicatePolicy", 400)
			return
		}
		if len(input.Target) > 8192 || len(input.Rules) > 65536 {
			http.Error(w, "recording URL or transformation rules too large", 400)
			return
		}
		if input.Rules != nil {
			if _, ruleErr := CompileRecordingRules(input.Rules); ruleErr != nil {
				http.Error(w, "invalid stubTemplateTransformationRules: "+ruleErr.Error(), 400)
				return
			}
		}
		u, parseErr := url.Parse(input.Target)
		if parseErr != nil || !validRecordingURL(u) {
			http.Error(w, "expected an HTTP(S) base URL without credentials, query or fragment", 400)
			return
		}
		if !s.recording.origins[recordingOrigin(u)] {
			http.Error(w, "target origin is not configured in SUPERMOCK_RECORDING_ORIGINS", 403)
			return
		}
		if s.recording.tlsErr != nil {
			http.Error(w, "recording TLS configuration unavailable", 503)
			return
		}
		session, err = store.StartProxyRecording(r.Context(), project, u.String(), string(input.DuplicatePolicy), string(input.Rules))
	case http.MethodDelete:
		id, parseErr := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		if parseErr != nil || id < 1 {
			http.Error(w, "expected a recording session id", 400)
			return
		}
		active, lookupErr := store.ProxyRecording(r.Context(), project)
		if lookupErr != nil {
			http.Error(w, "could not read recording session", 500)
			return
		}
		if active.ID != id || (active.WireOptions != "" && r.URL.Query().Get("discard") != "true") {
			http.Error(w, "recording changed or requires explicit discard", 409)
			return
		}
		err = store.StopProxyRecording(r.Context(), project, id)
	default:
		http.Error(w, "unsupported recording operation", 405)
		return
	}
	if errors.Is(err, storage.ErrConflict) {
		http.Error(w, "recording session changed; refresh its status", 409)
		return
	}
	if err != nil {
		http.Error(w, "could not access project recording", 500)
		return
	}
	// Templates can contain private match values. Status only needs a count.
	var rules []json.RawMessage
	if session.TransformationRules != "" && json.Unmarshal([]byte(session.TransformationRules), &rules) != nil {
		http.Error(w, "invalid stored recording rules", 500)
		return
	}
	type deferredRecording struct {
		Persist bool `json:"persist"`
		Repeats bool `json:"repeatsAsScenarios"`
	}
	var deferred *deferredRecording
	if session.WireOptions != "" {
		var opts wireRecordingOptions
		if json.Unmarshal([]byte(session.WireOptions), &opts) != nil {
			http.Error(w, "invalid recording settings", 500)
			return
		}
		deferred = &deferredRecording{opts.Persist == nil || *opts.Persist, opts.Repeats == nil || *opts.Repeats}
	}
	writeJSON(w, struct {
		models.ProxyRecording
		Deferred  *deferredRecording `json:"deferred,omitempty"`
		RuleCount int                `json:"ruleCount,omitempty"`
	}{session, deferred, len(rules)})
}

// An origin is chosen at session start. The incoming request only supplies
// the relative path and query. Redirects are recorded as upstream responses.
var recordingClient = newRecordingClient(nil)

func newRecordingClient(config *tls.Config) *http.Client {
	return &http.Client{
		Timeout:       20 * time.Second,
		Transport:     &http.Transport{TLSClientConfig: config, DisableCompression: true, IdleConnTimeout: 60 * time.Second, MaxIdleConns: 32},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

const recorderHop = "X-Supermock-Recorder-Hop"

func recordingHeaders(original http.Header) http.Header {
	h := original.Clone()
	for _, line := range h.Values("Connection") {
		for _, token := range strings.Split(line, ",") {
			h.Del(strings.TrimSpace(token))
		}
	}
	for _, name := range []string{"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization", "Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade", "Content-Length"} {
		h.Del(name)
	}
	return h
}

func recordingRequestHeaders(original http.Header) http.Header {
	h := recordingHeaders(original)
	for key := range h {
		switch strings.ToLower(key) {
		case "authorization", "cookie", "forwarded", "x-real-ip":
			h.Del(key)
		default:
			if strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
				h.Del(key)
			}
		}
	}
	return h
}

func (s *Rest) serveRecording(w http.ResponseWriter, r *http.Request, project int, target requestTarget) bool {
	store, ok := s.stubProvider.(proxyRecordingStore)
	if !ok || len(s.recording.origins) == 0 {
		return false
	}
	session, err := store.ProxyRecording(r.Context(), project)
	if err != nil {
		http.Error(w, "could not read recording session", 500)
		return true
	}
	if session.ID == 0 {
		return false
	}
	out := journalOutput(r)
	// Deferred sessions use their own atomic insert. Exclude filtered traffic
	// and avoid keeping a second copy of the response while staging.
	if out != nil && session.WireOptions != "" {
		out.enabled = false
	}
	status, logged := s.recordExchange(w, r, project, session, target)
	if out != nil && out.enabled {
		switch w.Header().Get("X-SuperMock-Recording") {
		case "created", "updated":
			out.proxied = true
		default:
			out.enabled = false
		}
	}
	if logged {
		return true
	}
	if logger, ok := s.journalLogger(r); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: target.path, Status: status})
	}
	return true
}

func (s *Rest) recordExchange(w http.ResponseWriter, r *http.Request, project int, session models.ProxyRecording, target requestTarget) (int, bool) {
	base, err := url.Parse(session.Target)
	if err != nil || !validRecordingURL(base) || !s.recording.origins[recordingOrigin(base)] {
		http.Error(w, "recording target is no longer configured", 403)
		return 403, false
	}
	if s.recording.tlsErr != nil {
		http.Error(w, "recording TLS configuration unavailable", 503)
		return 503, false
	}
	client := s.recording.clients[recordingPeer{project, recordingOrigin(base)}]
	if client == nil {
		client = recordingClient
	}
	var rules *RecordingRules
	if session.TransformationRules != "" {
		rules, err = CompileRecordingRules([]byte(session.TransformationRules))
		if err != nil {
			http.Error(w, "invalid stored recording rules", 500)
			return 500, false
		}
	}
	logged := false
	status := forwardRecording(w, r, project, target, *base, client, nil, func(ctx context.Context, stub models.RestStub, body []byte) (string, error) {
		if session.WireOptions != "" {
			disposition, err := s.stageWireCapture(r, target, body, project, session, stub)
			logged = err == nil && disposition == "staged"
			return disposition, err
		}
		if rules != nil {
			// Match the public path and the same sanitized headers as the proxy.
			req := r.Clone(ctx)
			req.URL.Path, _ = url.PathUnescape(target.path)
			req.URL.RawPath, req.RequestURI = target.path, target.full
			req.Header = recordingRequestHeaders(r.Header)
			m, err := mappingFromStub(stub)
			if err != nil {
				return "", err
			}
			keep, err := rules.transform(&m, req, target, body)
			if err != nil {
				return "", err
			}
			if !keep {
				return "discarded", nil
			}
			stub, err = m.stub(project)
			if err != nil {
				return "", err
			}
		}
		if session.DuplicatePolicy != "" {
			return s.saveProxyCapture(ctx, project, session, stub)
		}
		_, err := s.stubSaver.SaveStub(ctx, stub)
		return "created", err
	})
	return status, logged
}

type proxyCaptureWriter interface {
	ApplyProxyMappings(context.Context, int, models.ProxyRecording, func([]models.RestStub) ([]models.RestStub, error)) (int, error)
}

func (s *Rest) saveProxyCapture(ctx context.Context, project int, session models.ProxyRecording, stub models.RestStub) (string, error) {
	writer, ok := s.stubSaver.(proxyCaptureWriter)
	if !ok {
		return "", errors.New("proxy recording policies unavailable")
	}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(mapping)
	if err != nil {
		return "", err
	}
	disposition := "created"
	count, err := writer.ApplyProxyMappings(ctx, project, session, func(current []models.RestStub) ([]models.RestStub, error) {
		changes, err := planCaptures(current, project, []json.RawMessage{raw}, recording.Policy(session.DuplicatePolicy), "proxy-"+strconv.FormatInt(session.ID, 10))
		if len(changes) == 1 && changes[0].ID != 0 {
			disposition = "updated"
		}
		return changes, err
	})
	if err == nil && count == 0 {
		return "ignored", nil
	}
	return disposition, err
}

func forwardRecording(w http.ResponseWriter, r *http.Request, project int, target requestTarget, base url.URL, client *http.Client, rewrite *runnerproxy.OriginRewrite, save func(context.Context, models.RestStub, []byte) (string, error)) int {
	fail := func(status int, message string) int { http.Error(w, message, status); return status }
	if r.Header.Get(recorderHop) != "" {
		return fail(508, "recording loop")
	}
	if !runnerproxy.CanForwardMethod(r.Method) {
		return fail(405, "unsupported recording method")
	}
	relative, err := url.PathUnescape(target.path)
	if err != nil || strings.Contains(relative, "\\") {
		return fail(400, "invalid recording path")
	}
	for _, segment := range strings.Split(relative, "/") {
		if segment == "." || segment == ".." {
			return fail(400, "invalid recording path segment")
		}
	}
	base.RawPath = strings.TrimSuffix(base.EscapedPath(), "/") + target.path
	base.Path, _ = url.PathUnescape(base.RawPath)
	base.RawQuery, base.ForceQuery = r.URL.RawQuery, r.URL.ForceQuery
	var body []byte
	var source io.Reader = r.Body
	if save != nil {
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			var size *http.MaxBytesError
			if errors.As(err, &size) {
				return fail(413, "recorded request exceeds 1 MiB")
			}
			return fail(400, "could not read request body")
		}
		source = bytes.NewReader(body)
	}
	out, err := http.NewRequestWithContext(r.Context(), r.Method, base.String(), source)
	if err != nil {
		return fail(400, "invalid recording request")
	}
	out.Header = recordingRequestHeaders(r.Header)
	if rewrite != nil && out.Header.Get("Range") == "" {
		out.Header.Set("Accept-Encoding", "identity")
	}
	if save == nil {
		out.ContentLength = r.ContentLength
	}
	out.Header.Set(recorderHop, "1")
	response, err := client.Do(out)
	if err != nil {
		return fail(502, "recording upstream unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 599 {
		return fail(502, "unsupported upstream status")
	}
	headers := recordingHeaders(response.Header)
	if save == nil || r.Method == http.MethodHead || response.StatusCode == http.StatusNotModified {
		if size := response.Header.Get("Content-Length"); size != "" {
			headers.Set("Content-Length", size)
		}
	}
	if save == nil {
		changeBody := rewrite.Prepare(headers, r.Method, response.StatusCode)
		writeRecordingHead(w, headers, response.StatusCode, "forwarded")
		var dest io.Writer = w
		if response.ContentLength < 0 || strings.HasPrefix(strings.ToLower(headers.Get("Content-Type")), "text/event-stream") {
			controller := http.NewResponseController(w)
			if err := controller.Flush(); err == nil {
				dest = flushingWriter{w, controller}
			} else if !errors.Is(err, http.ErrNotSupported) {
				panic(http.ErrAbortHandler)
			}
		}
		if err := rewrite.CopyBody(dest, response.Body, changeBody); err != nil {
			panic(http.ErrAbortHandler)
		}
		return response.StatusCode
	}
	const maxResponse = 5 << 20
	reply, err := io.ReadAll(io.LimitReader(response.Body, maxResponse+1))
	if err != nil || len(reply) > maxResponse {
		return fail(502, "could not record upstream response (5 MiB maximum)")
	}
	stub, err := proxyRecordedStub(project, target.full, r.Method, body, response.StatusCode, headers, reply)
	if err != nil {
		return fail(422, "cannot represent the upstream exchange as a stub")
	}
	disposition, err := save(r.Context(), stub, body)
	if err != nil && !errors.Is(err, storage.ErrConflict) {
		return fail(500, "upstream replied but the recording could not be saved")
	}
	if err != nil {
		disposition = "conflict"
	}
	changeBody := rewrite.Prepare(headers, r.Method, response.StatusCode)
	writeRecordingHead(w, headers, response.StatusCode, disposition)
	if err := rewrite.CopyBody(w, bytes.NewReader(reply), changeBody); err != nil {
		panic(http.ErrAbortHandler)
	}
	return response.StatusCode
}

type flushingWriter struct {
	writer     io.Writer
	controller *http.ResponseController
}

func (w flushingWriter) Write(b []byte) (int, error) {
	n, err := w.writer.Write(b)
	if err == nil {
		err = w.controller.Flush()
	}
	return n, err
}

func writeRecordingHead(w http.ResponseWriter, headers http.Header, status int, disposition string) {
	for name, values := range headers {
		w.Header()[name] = values
	}
	w.Header().Set("X-SuperMock-Recording", disposition)
	w.WriteHeader(status)
}

func proxyRecordedStub(project int, target, method string, body []byte, status int, headers http.Header, reply []byte) (models.RestStub, error) {
	urlRule, err := models.NewExactURL(target)
	if err != nil {
		return models.RestStub{}, err
	}
	rules := &models.RequestConditions{URL: urlRule}
	if len(body) > 0 {
		rules.BodyPatterns = []models.BodyMatcher{models.RecordedBodyMatcher(body)}
	}
	stored := responseHeaders{}
	for name, values := range headers {
		switch http.CanonicalHeaderKey(name) {
		case "Set-Cookie", "Date", "X-Supermock-Recording":
			continue
		}
		if len(values) > 0 {
			stored[name] = values
		}
	}
	headerJSON, _ := json.Marshal(stored)
	stub := models.RestStub{ProjectId: project, Method: method, Path: anyURL, RequestConditions: rules, ResponseStatus: status,
		Type: "text", ResponseBody: string(reply), ResponseHeaders: string(headerJSON), QueryParams: "{}", ResponseSequence: "[]"}
	if !utf8.Valid(reply) || bytes.IndexByte(reply, 0) >= 0 {
		stub.Type, stub.ResponseBody = "base64", base64.StdEncoding.EncodeToString(reply)
	}
	stub.Name = recordedStubName(stub, target)
	return stub, validateRestStub(stub)
}

func recordedStubName(stub models.RestStub, target string) string {
	digest := sha256.Sum256([]byte(importRouteKey(stub)))
	path, _, _ := strings.Cut(target, "?")
	label := []rune(path)
	if len(label) > 100 {
		label = label[:100]
	}
	return fmt.Sprintf("Recorded %s %s [%x]", stub.Method, string(label), digest[:8])
}
