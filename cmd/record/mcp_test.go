package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type mcpTestSession struct {
	t   *testing.T
	ctx context.Context
	*mcp.ClientSession
}

func connectMCP(t *testing.T, handler http.HandlerFunc, args ...string) *mcpTestSession {
	t.Helper()
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("missing API authentication")
		}
		handler(w, r)
	}))
	t.Cleanup(api.Close)
	return openMCPSession(t, api.URL, args...)
}

func openMCPSession(t *testing.T, api string, args ...string) *mcpTestSession {
	t.Helper()
	server, err := newMCPServer(append([]string{"--api", api}, args...), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(server.recording.close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	a, b := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(ctx, b, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return &mcpTestSession{t, ctx, cs}
}

func (s *mcpTestSession) call(name string, args map[string]any, wantErr bool) string {
	s.t.Helper()
	result, err := s.CallTool(s.ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil || len(result.Content) != 1 {
		s.t.Fatal(name, err, result)
	}
	value := result.Content[0].(*mcp.TextContent).Text
	if result.IsError != wantErr || strings.Contains(value, "private-token") {
		s.t.Fatal(name, result.IsError, value)
	}
	return value
}

func TestMCPAccountAndProjects(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/validate-token":
			fmt.Fprint(w, `{"id":7,"user":"Pat","role":"user","accessToken":"private-token"}`)
		case "GET /api/v1/projects":
			fmt.Fprint(w, `[{"name":"Stock","id":9},{"name":"other","id":3},{"name":"stock-api","id":5}]`)
		case "POST /api/v1/projects":
			var data map[string]string
			if json.NewDecoder(r.Body).Decode(&data) != nil || len(data) != 1 || data["name"] != "Orders" {
				t.Error(data)
			}
			fmt.Fprint(w, `{"name":"Orders","id":12}`)
		default:
			t.Error(r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if got := s.call("who_am_i", map[string]any{}, false); got != `{"id":7,"role":"user","username":"Pat"}` {
		t.Fatal(got)
	}
	got := s.call("search_my_mock_apis", map[string]any{"query": "STOCK", "page": 2, "limit": 1}, false)
	if got != `{"mockApis":[{"id":"9","name":"Stock"}],"total":2}` {
		t.Fatal(got)
	}
	s.call("search_my_mock_apis", map[string]any{"page": 0}, true)
	s.call("search_my_mock_apis", map[string]any{"limit": -1}, true)
	s.call("create_mock_api", map[string]any{"name": " "}, true)
	s.call("create_mock_api", map[string]any{"name": "Orders", "type": "other"}, true)
	if got := s.call("create_mock_api", map[string]any{"name": " Orders ", "type": "graphql"}, false); got != `{"id":"12","name":"Orders"}` {
		t.Fatal(got)
	}
}

func TestMCPDisabledToolsAndErrors(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/validate-token" {
			t.Error("unexpected request", r.URL.Path)
		}
		http.Error(w, "private-token", 403)
	}, "--read-only", "--disabled-tools=search_my_mock_apis")
	tools, err := s.ListTools(s.ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range tools.Tools {
		if !tool.Annotations.ReadOnlyHint || tool.Name == "search_my_mock_apis" {
			t.Fatal(tool)
		}
		found = found || tool.Name == "who_am_i"
	}
	if !found {
		t.Fatal("missing identity")
	}
	if got := s.call("who_am_i", map[string]any{}, true); !strings.Contains(got, "403") {
		t.Fatal(got)
	}
	for _, tool := range []string{"search_my_mock_apis", "create_mock_api", "delete_mock_api"} {
		if _, err := s.CallTool(s.ctx, &mcp.CallToolParams{Name: tool, Arguments: map[string]any{}}); err == nil {
			t.Fatal("disabled tool callable", tool)
		}
	}
	if _, err := newMCPServer([]string{"--disabled-tools=misspelled"}, io.Discard); err == nil {
		t.Fatal("unknown tool silently ignored")
	}
	t.Setenv("SUPERMOCK_TOKEN", "")
	if _, err := newMCPServer(nil, io.Discard); err == nil {
		t.Fatal("accepted missing token")
	}
}

func TestMCPRefusesAPIRedirect(t *testing.T) {
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed redirect") }))
	defer redirect.Close()
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, redirect.URL, 307) })
	if got := s.call("who_am_i", map[string]any{}, true); !strings.Contains(got, "307") {
		t.Fatal(got)
	}
}

func TestMCPStdio(t *testing.T) {
	if api := os.Getenv("SUPERMOCK_MCP_TEST_CHILD"); api != "" {
		if err := runCommand([]string{"mcp", "--api", api, "--read-only"}, os.Stdout, os.Stderr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects" || r.Header.Get("Authorization") != "Bearer private-token" {
			t.Error("invalid stdio request")
		}
		fmt.Fprint(w, `[{"id":3,"name":"Live"}]`)
	}))
	defer api.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMCPStdio$")
	cmd.Env = append(os.Environ(), "SUPERMOCK_MCP_TEST_CHILD="+api.URL, "SUPERMOCK_TOKEN=private-token")
	client := mcp.NewClient(&mcp.Implementation{Name: "stdio-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	s := mcpTestSession{t, ctx, session}
	if got := s.call("search_my_mock_apis", map[string]any{}, false); !strings.Contains(got, "Live") {
		t.Fatal(got)
	}
}

func TestMCPDeleteMockAPI(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "DELETE" || r.URL.RawQuery != "" {
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/api/v1/mock-apis/17":
			w.WriteHeader(204)
		case "/api/v1/mock-apis/18":
			http.Error(w, "private-token", 403)
		default:
			t.Error("unexpected deletion", r.URL.Path)
			w.WriteHeader(500)
		}
	})
	for _, bad := range []string{"", "0", "-2", "2147483648", "17/../18", "17?all=true", "/projects/17"} {
		if got := s.call("delete_mock_api", map[string]any{"mockApiId": bad}, true); !strings.Contains(got, "invalid mockApiId") {
			t.Fatal(got)
		}
	}
	if got := s.call("delete_mock_api", map[string]any{"mockApiId": "18"}, true); !strings.Contains(got, "403") {
		t.Fatal(got)
	}
	if got := s.call("delete_mock_api", map[string]any{"mockApiId": "17"}, false); got != `{"deleted":"17"}` {
		t.Fatal(got)
	}
	disabled := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("disabled tool contacted server") }, "--disabled-tools=delete_mock_api")
	if _, err := disabled.CallTool(disabled.ctx, &mcp.CallToolParams{Name: "delete_mock_api", Arguments: map[string]any{"mockApiId": "17"}}); err == nil {
		t.Fatal("disabled deletion callable")
	}
}
