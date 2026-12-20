package rest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gorilla/mux"
)

const requesterBodyLimit = 1 << 20

type httpTestInput struct {
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	Headers    responseHeaders `json:"headers"`
	Body       *string         `json:"body"`
	Base64Body *string         `json:"base64Body"`
}

type httpTestResult struct {
	Status     int         `json:"status"`
	Headers    http.Header `json:"headers"`
	Body       string      `json:"body,omitempty"`
	Base64Body string      `json:"base64Body,omitempty"`
	Elapsed    int64       `json:"elapsedMs"`
	Truncated  bool        `json:"truncated,omitempty"`
	Aborted    bool        `json:"aborted,omitempty"`
}

func (s *Rest) testHTTPRequest(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request JSON exceeds 2 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "cannot read request", 400)
		return
	}
	var input httpTestInput
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !utf8.Valid(raw) || !json.Valid(raw) || !uniqueJSONValue(json.NewDecoder(bytes.NewReader(raw)), 0, false) || dec.Decode(&input) != nil {
		http.Error(w, "invalid test request JSON or headers", 400)
		return
	}
	// The outer project guard has checked the caller's write permission.
	// Construct a fresh mock request so no session headers or cookies follow it.
	id, _ := strconv.Atoi(mux.Vars(r)["project_id"])
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	req, err := input.request(ctx, id, r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	defer req.Body.Close()
	result := runMockRequest(s.ServeStub, req)
	if ctx.Err() != nil {
		http.Error(w, "mock request timed out or was cancelled", http.StatusGatewayTimeout)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (in httpTestInput) request(ctx context.Context, project int, outer *http.Request) (*http.Request, error) {
	if !mockRequestMethod(in.Method) {
		return nil, errors.New("unsupported HTTP method")
	}
	if !strings.HasPrefix(in.Path, "/") || strings.HasPrefix(in.Path, "//") || strings.ContainsAny(in.Path, "#\\ ") || len(in.Path) > 16384 {
		return nil, errors.New("expected a project path starting with / and optional query")
	}
	target, err := url.ParseRequestURI(in.Path)
	if err != nil || target.IsAbs() || target.Host != "" || strings.ContainsAny(target.Path, "\x00\r\n") {
		return nil, errors.New("invalid project path")
	}
	var body []byte
	switch {
	case in.Body != nil && in.Base64Body != nil:
		return nil, errors.New("choose body or base64Body")
	case in.Body != nil:
		body = []byte(*in.Body)
	case in.Base64Body != nil:
		body, err = base64.StdEncoding.DecodeString(*in.Base64Body)
		if err != nil {
			return nil, errors.New("invalid base64Body")
		}
	}
	if len(body) > requesterBodyLimit {
		return nil, errors.New("mock request body exceeds 1 MiB")
	}
	path := "/projects/" + strconv.Itoa(project) + in.Path
	req, err := http.NewRequestWithContext(ctx, in.Method, path, bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("invalid mock request")
	}
	req.RequestURI = path
	req.Host, req.RemoteAddr, req.TLS = outer.Host, outer.RemoteAddr, outer.TLS
	for key, values := range in.Headers {
		name := http.CanonicalHeaderKey(key)
		switch name {
		case "Host", "Content-Length", "Transfer-Encoding", "Connection", "Keep-Alive", "Upgrade", "Trailer", "Te", "Expect", "Proxy-Connection":
			return nil, errors.New("host and transport headers are managed by the requester")
		}
		req.Header[name] = values
	}
	if len(body) > 0 {
		req.Header.Set("Content-Length", strconv.Itoa(len(body)))
	}
	return req, nil
}

// Never pass the mock's headers (particularly Location and Set-Cookie) to
// the management response, or follow a redirect out of the project.
func runMockRequest(serve http.HandlerFunc, req *http.Request) (result httpTestResult) {
	start := time.Now()
	writer := &mockCapture{headers: make(http.Header), head: req.Method == http.MethodHead}
	defer func() {
		if caught := recover(); caught != nil {
			if caught != http.ErrAbortHandler {
				panic(caught)
			}
			result.Aborted = true
		}
		result.Elapsed = time.Since(start).Milliseconds()
		result.Status = writer.status
		if result.Status == 0 && !result.Aborted {
			result.Status = http.StatusOK
		}
		result.Headers = writer.headers
		result.Truncated = writer.truncated
		raw := writer.body.Bytes()
		if utf8.Valid(raw) && !bytes.ContainsRune(raw, 0) {
			result.Body = string(raw)
		} else {
			result.Base64Body = base64.StdEncoding.EncodeToString(raw)
		}
	}()
	serve(writer, req)
	return
}

type mockCapture struct {
	headers         http.Header
	status          int
	body            bytes.Buffer
	truncated, head bool
}

func (w *mockCapture) Header() http.Header { return w.headers }
func (w *mockCapture) WriteHeader(status int) {
	if w.status == 0 && (status >= 200 || status == http.StatusSwitchingProtocols) {
		w.status = status
	}
}
func (w *mockCapture) Flush() { w.WriteHeader(http.StatusOK) }
func (w *mockCapture) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if !w.head && w.status != http.StatusNoContent && w.status != http.StatusNotModified {
		n := min(len(data), requesterBodyLimit-w.body.Len())
		w.body.Write(data[:n])
		w.truncated = w.truncated || n < len(data)
	}
	return len(data), nil
}
