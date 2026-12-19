package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPHTTPAuthScope(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	t.Setenv("ORDER_TEST_KEY", "order-secret")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		want := "Bearer order-secret"
		switch r.URL.Path {
		case "/projects/1/implicit", "/disabled":
			want = ""
		case "/override":
			want = "Basic explicit"
		case "/echo":
			w.Header().Set("X-Echo", r.Header.Get("Authorization"))
		case "/echo-body":
			fmt.Fprint(w, r.Header.Get("Authorization"))
		case "/auth":
		default:
			t.Error(r.URL)
		}
		if r.Header.Get("Authorization") != want {
			t.Error("unexpected credential", r.URL.Path)
		}
	}))
	defer api.Close()
	cfg := filepath.Join(t.TempDir(), "auth.yaml")
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf("authenticators:\n  %q:\n    type: header_token\n    headerName: authorization\n    prefix: Bearer\n    tokenEnv: ORDER_TEST_KEY\n", strings.TrimPrefix(api.URL, "http://"))), 0600); err != nil {
		t.Fatal(err)
	}
	auth, allow := "--http-auth-config="+cfg, "--allow-http-origin="+api.URL
	call := func(s *mcpTestSession, path string, headers map[string]string, wantErr bool) {
		t.Helper()
		in := map[string]any{"method": "GET", "absoluteUrl": api.URL + path}
		if headers != nil {
			in["headers"] = headers
		}
		got := s.call("make_http_request", in, wantErr)
		if strings.Contains(got, "order-secret") {
			t.Fatal("credential echoed to client")
		}
	}
	call(openMCPSession(t, api.URL, auth), "/projects/1/implicit", nil, false)
	s := openMCPSession(t, api.URL, allow, auth)
	call(s, "/auth", nil, false)
	call(s, "/override", map[string]string{"AUTHORIZATION": "Basic explicit"}, false)
	call(s, "/echo", nil, true)
	call(s, "/echo-body", nil, true)
	call(openMCPSession(t, api.URL, allow, auth, "--no-http-auth-injection"), "/disabled", nil, false)
}

func TestMCPHTTPAuthConfig(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	file := filepath.Join(t.TempDir(), "config.yaml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{
		"headerName: Host, token: sensitive",
		"headerName: X-Auth, token: private-token",
		"headerName: X-Auth, tokenEnv: SUPERMOCK_TOKEN",
		"headerName: X-Auth, token: sensitive, tokenEnv: SUPERMOCK_TOKEN",
		"headerName: X-Auth, token: sensitive, typo: invalid",
		"headerName: X-Auth, token: [sensitive]",
	} {
		write("authenticators:\n  example.org: {type: header_token, " + bad + "}\n")
		if _, err := newMCPServer([]string{"--http-auth-config=" + file}, io.Discard); err == nil || strings.Contains(err.Error(), "sensitive") || strings.Contains(err.Error(), "private-token") {
			t.Fatal("unsafe authenticator validation")
		}
	}
	write("authenticators:\n  EXAMPLE.ORG: {type: header_token, headerName: X-Key, token: test-key}\n")
	auth, err := loadHTTPAuth(file, "private-token")
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]string{"https://example.org:443/foo": "test-key", "http://example.org:80": "test-key", "https://example.org:8443": "", "https://sub.example.org": ""} {
		req, err := http.NewRequest("GET", raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		auth.apply(req, httpOrigins{originKey(req.URL): true})
		if req.Header.Get("X-Key") != want {
			t.Error(raw)
		}
	}
	u, _ := url.Parse("http://[::1]:9000")
	if authDomain(u) != "[::1]:9000" {
		t.Fatal(authDomain(u))
	}
}
