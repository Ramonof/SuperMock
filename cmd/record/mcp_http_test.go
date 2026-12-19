package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPHTTPMockRoutes(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" || r.URL.RequestURI() != "/prefix/projects/2/items?id=45" || r.Method != "PATCH" || r.Header.Get("X-Example") != "test" {
			t.Error("unexpected mock request", r.Method, r.URL)
		}
		b, err := io.ReadAll(r.Body)
		if err != nil || string(b) != "updated" {
			t.Error(string(b), err)
		}
		w.Header().Set("X-Result", "yes")
		w.WriteHeader(422)
		_, _ = w.Write([]byte("ошибка"))
	}))
	defer api.Close()
	base := api.URL + "/prefix"
	s := openMCPSession(t, base)
	target := base + "/projects/2/items?id=45"
	got := s.call("make_http_request", map[string]any{"method": "PATCH", "absoluteUrl": target, "body": "updated", "headers": map[string]string{"X-Example": "test"}}, false)
	var result struct {
		Status  int
		Body    string
		Headers http.Header
	}
	if err := json.Unmarshal([]byte(got), &result); err != nil || result.Status != 422 || result.Body != "ошибка" || result.Headers.Get("X-Result") != "yes" {
		t.Fatal(got, err)
	}
	for _, suffix := range []string{"/api/v1/users", "/projects/2/../../api/v1/users", "/projects/2/%2e%2e/admin", "/projects/2/%252e%252e/admin", "/projects/0/example", "/projects/2/abc#frag", "/projects/2/..%5cadmin"} {
		s.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": base + suffix}, true)
	}
	for _, args := range []map[string]any{{"method": "CONNECT"}, {"body": "", "bodyAsBase64": ""}, {"bodyAsBase64": "@@"}, {"headers": map[string]string{"Host": "different.example"}}} {
		if args["method"] == nil {
			args["method"] = "GET"
		}
		args["absoluteUrl"] = target
		s.call("make_http_request", args, true)
	}
	reader := openMCPSession(t, base, "--read-only")
	if _, err := reader.CallTool(reader.ctx, &mcp.CallToolParams{Name: "make_http_request", Arguments: map[string]any{"method": "GET", "absoluteUrl": target}}); err == nil {
		t.Fatal("HTTP tool available under read-only")
	}
}

func TestMCPHTTPAllowedOrigin(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	blocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request or redirect") }))
	defer blocked.Close()
	allowed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != "\x00\xff" || r.Header.Get("Authorization") != "Bearer mock" {
				t.Error("binary request or explicit auth missing")
			}
			_, _ = w.Write(data)
		case "/redirect":
			http.Redirect(w, r, blocked.URL+"/projects/1/target", 307)
		case "/large":
			_, _ = io.WriteString(w, strings.Repeat("A", mcpBodyLimit+1))
		default:
			t.Error("wrong route")
		}
	}))
	defer allowed.Close()
	denied := openMCPSession(t, blocked.URL)
	if got := denied.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": allowed.URL + "/redirect"}, true); !strings.Contains(got, "origin") {
		t.Fatal(got)
	}
	s := openMCPSession(t, blocked.URL, "--allow-http-origin="+allowed.URL)
	got := s.call("make_http_request", map[string]any{"method": "POST", "absoluteUrl": allowed.URL + "/bin", "bodyAsBase64": "AP8=", "headers": map[string]string{"Authorization": "Bearer mock"}}, false)
	if !strings.Contains(got, `"bodyAsBase64":"AP8="`) {
		t.Fatal(got)
	}
	got = s.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": allowed.URL + "/redirect"}, false)
	if !strings.Contains(got, `"status":307`) {
		t.Fatal(got)
	}
	s.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": allowed.URL + "/large"}, true)
	for _, origin := range []string{"ftp://example.org", "http://user:pass@example.org", "https://example.org/api", "https://example.org?q=1", "*"} {
		if _, err := newMCPServer([]string{"--allow-http-origin=" + origin}, io.Discard); err == nil {
			t.Fatal(origin)
		}
	}
}
