package main

import (
	"bufio"
	"context"
	"fmt"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type mcpBearer string

func (b mcpBearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(req)
}

func remoteServer(t *testing.T, api string, args ...string) (*remoteMCP, string) {
	t.Helper()
	s, _, err := remoteMCPConfig(append([]string{"--api", api}, args...), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(s)
	s.public, _ = url.Parse("http://" + server.Listener.Addr().String())
	server.Start()
	t.Cleanup(server.Close)
	return s, server.URL
}

func connectRemote(t *testing.T, base, token string) *mcpTestSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: base + "/mcp", HTTPClient: &http.Client{Transport: mcpBearer(token)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return &mcpTestSession{t, ctx, cs}
}

func TestMCPRemotePrincipals(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "machine-secret")
	var revoked atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/validate-token" {
			t.Error(r.URL)
			w.WriteHeader(404)
			return
		}
		switch r.Header.Get("Authorization") {
		case "Bearer key-alice":
			if revoked.Load() {
				http.Error(w, "sensitive upstream response", 401)
				return
			}
			fmt.Fprint(w, `{"id":1,"user":"alice","role":"user","accessToken":"secret"}`)
		case "Bearer key-bob":
			fmt.Fprint(w, `{"id":2,"user":"bob","role":"user"}`)
		default:
			t.Error("unexpected credential")
			w.WriteHeader(401)
		}
	}))
	defer api.Close()
	_, base := remoteServer(t, api.URL, "--read-only", "--disabled-tools=search_my_mock_apis")
	alice, bob := connectRemote(t, base, "key-alice"), connectRemote(t, base, "key-bob")
	list, err := alice.ListTools(alice.ctx, nil)
	if err != nil || len(list.Tools) == 0 {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if !tool.Annotations.ReadOnlyHint || tool.Name == "search_my_mock_apis" || strings.Contains(tool.Name, "file") || strings.Contains(tool.Name, "recording") {
			t.Error(tool.Name)
		}
	}
	done := make(chan bool, 2)
	for name, session := range map[string]*mcpTestSession{"alice": alice, "bob": bob} {
		go func() {
			defer func() { done <- true }()
			for range 3 {
				res, err := session.CallTool(session.ctx, &mcp.CallToolParams{Name: "who_am_i", Arguments: map[string]any{}})
				if err != nil || len(res.Content) != 1 {
					t.Error(err)
					return
				}
				data := res.Content[0].(*mcp.TextContent).Text
				if !strings.Contains(data, name) || strings.Contains(data, "secret") {
					t.Error(data)
				}
			}
		}()
	}
	<-done
	<-done
	revoked.Store(true)
	if _, err := alice.ListTools(alice.ctx, nil); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Errorf("after revocation: %v", err)
	}
	if !strings.Contains(bob.call("who_am_i", map[string]any{}, false), "bob") {
		t.Error("unrelated account revoked")
	}
}

func TestMCPRemoteBoundary(t *testing.T) {
	for _, args := range [][]string{{"--listen", ":8091"}, {"--api", "http://remote.example"}, {"--public-url", "http://remote.example"}, {"--public-url", "https://m.example/path"}, {"--file-dir", "."}, {"--disabled-tools", "unknown"}} {
		if _, _, err := remoteMCPConfig(args, io.Discard); err == nil {
			t.Error(args)
		}
	}
	s, _, err := remoteMCPConfig([]string{"--public-url", "https://m.example", "--listen", ":8091"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		host, path, origin string
		auth               []string
		status             int
	}{
		{"evil", "/mcp", "", nil, 403}, {"m.example", "/mcp", "https://bad", nil, 403}, {"m.example", "/mcp?token=bad", "", nil, 400}, {"m.example", "/other", "", nil, 404}, {"m.example", "/mcp", "https://m.example", nil, 401}, {"m.example", "/mcp", "", []string{"Bearer a", "Bearer b"}, 401},
	} {
		req := httptest.NewRequest("POST", "https://"+tt.host+tt.path, nil)
		if tt.origin != "" {
			req.Header.Set("Origin", tt.origin)
		}
		req.Header["Authorization"] = tt.auth
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != tt.status || tt.status == 401 && w.Header().Get("WWW-Authenticate") == "" {
			t.Error(tt, w.Code)
		}
	}
}
func TestMCPRemoteServeCLI(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	rd, wr := io.Pipe()
	defer rd.Close()
	done := make(chan error, 1)
	go func() { done <- runMCP(ctx, []string{"serve", "--listen", "127.0.0.1:0"}, wr); wr.Close() }()
	line, err := bufio.NewReader(rd).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(strings.TrimSpace(strings.TrimPrefix(line, "Serving MCP at ")))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal(resp.Status)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
