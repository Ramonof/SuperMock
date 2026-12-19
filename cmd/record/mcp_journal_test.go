package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"testing"
)

func TestMCPJournalCriteriaAndStateReset(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.RequestURI() {
		case "POST /api/v1/projects/8/stub-requests?limit=3":
			const expected = `{"methodPattern":"PUT|POST","pathPattern":"^/books","headers":{"X-Trace":{"matches":"west.*"}},"bodyPatterns":[{"matches":".*title.*"},{"matchesJsonPath":{"expression":"$.price","matches":"12"}}]}`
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
	got := s.call("search_request_journal", map[string]any{"mockApiId": "8", "method": "PUT|POST", "url": "^/books", "limit": 3, "headerName": "X-Trace", "headerValuePattern": "west.*", "bodyPattern": ".*title.*", "bodyJsonPath": "$.price", "bodyJsonPathValuePattern": "12"}, false)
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
