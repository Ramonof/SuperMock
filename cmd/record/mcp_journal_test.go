package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPJournalCriteriaAndStateReset(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /api/v1/projects/8/stub-requests?limit=3":
			const expected = `{"methodPattern":"PUT|POST","pathPattern":"^/books","clientIp":{"matches":"2001:db8:.*"},"headers":{"X-Trace":{"matches":"west.*"}},"bodyPatterns":[{"matches":".*title.*"},{"matchesJsonPath":{"expression":"$.price","matches":"12"}}]}`
			var got, want any
			if json.Unmarshal(body, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil || !reflect.DeepEqual(got, want) {
				t.Error(string(body))
			}
			fmt.Fprint(w, `[{"id":9007199254740993}]`)
		case "POST /api/v1/projects/8/scenarios/reset?scope=project", "DELETE /api/v1/projects/8/stub-requests":
			if len(body) > 0 {
				t.Error("reset payload", string(body))
			}
			w.WriteHeader(204)
		default:
			t.Error("unexpected request", r.Method, r.URL)
			w.WriteHeader(500)
		}
	})
	got := s.call("search_request_journal", map[string]any{"mockApiId": "8", "method": "PUT|POST", "url": "^/books", "clientIpPattern": "2001:db8:.*", "limit": 3, "headerName": "X-Trace", "headerValuePattern": "west.*", "bodyPattern": ".*title.*", "bodyJsonPath": "$.price", "bodyJsonPathValuePattern": "12"}, false)
	if got != `{"requests":[{"id":9007199254740993}]}` {
		t.Fatal(got)
	}
	for k, v := range map[string]any{"limit": 501, "headerName": "X-Trace", "headerValuePattern": "a", "bodyJsonPathValuePattern": "b"} {
		s.call("search_request_journal", map[string]any{"mockApiId": "8", k: v}, true)
	}
	for _, name := range []string{"reset_request_journal", "reset_state"} {
		s.call(name, map[string]any{"mockApiId": "8"}, false)
	}
}

func TestMCPJournalClientIPIsOptional(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if r.Method != "POST" || r.URL.RequestURI() != "/api/v1/projects/8/stub-requests?limit=100" || !reflect.DeepEqual(body, map[string]any{"methodPattern": ".*"}) {
			t.Error(r.Method, r.URL, body)
		}
		fmt.Fprint(w, `[]`)
	})
	if got := s.call("search_request_journal", map[string]any{"mockApiId": "8"}, false); got != `{"requests":[]}` {
		t.Fatal(got)
	}
	if _, err := s.CallTool(s.ctx, &mcp.CallToolParams{Name: "search_request_journal", Arguments: map[string]any{"mockApiId": "8", "clientIpPattern": 42}}); err == nil {
		t.Fatal("expected schema validation error for a numeric IP pattern")
	}
}
