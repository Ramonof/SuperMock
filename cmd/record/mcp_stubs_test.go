package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMCPStubLifecycleAndFilters(t *testing.T) {
	const single = `{"name":"item","request":{"method":"GET","urlPath":"/items"},"response":{"status":201,"body":"yes"}}`
	const bundle = `{"mappings":[` + single + "]}"
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/projects/4/wiremock":
			if string(body) != bundle {
				t.Error(string(body))
			}
			fmt.Fprint(w, `{"imported":1}`)
		case "GET /api/v1/projects/4/stub":
			row := models.RestStub{ProjectId: 4, ID: 3, Name: "item", Path: "/items", Method: "GET", ResponseStatus: 201, ResponseBody: "yes", Type: "text", ResponseSequence: "[]", QueryParams: "{}"}
			other := row
			other.ID = 7
			other.Type = "script"
			other.Name = "other"
			exact := row
			exact.ID = 9
			exact.Path = "*"
			exact.ResponseStatus = 200
			rule, _ := models.NewExactURL("/items?x=one")
			exact.RequestConditions = &models.RequestConditions{URL: rule}
			_ = json.NewEncoder(w).Encode([]models.RestStub{exact, other, row})
		case "PUT /api/v1/projects/4/stub/3":
			var row models.RestStub
			if json.Unmarshal(body, &row) != nil || row.ID != 3 || row.ProjectId != 4 || row.Path != "/items" || row.ResponseBody != "yes" || row.ResponseStatus != 201 {
				t.Error(string(body))
			}
			fmt.Fprint(w, body)
		case "DELETE /api/v1/projects/4/stub/3":
			w.WriteHeader(204)
		case "GET /api/v1/projects/4/wiremock":
			fmt.Fprint(w, bundle)
		case "PUT /api/v1/projects/4/wiremock":
			if string(body) != `{"mappings":[]}` || r.Header.Get("If-Match") != mappingETag([]byte(bundle)) {
				t.Error("missing conditional replacement")
			}
			w.WriteHeader(412)
		default:
			t.Error("unexpected call", r.Method, r.URL)
			w.WriteHeader(500)
		}
	})
	if got := s.call("import_stubs_to_mock_api", map[string]any{"mockApiId": "4", "stubsJson": "[" + single + "]"}, false); got != `{"imported":1}` {
		t.Fatal(got)
	}
	got := s.call("search_stub_mappings", map[string]any{"mockApiId": "4", "method": "GET|PUT", "name": "^it", "url": "^/items$", "responseStatus": 201, "limit": 1}, false)
	var result struct {
		Mappings []json.RawMessage
		Total    int
	}
	if json.Unmarshal([]byte(got), &result) != nil || result.Total != 1 || len(result.Mappings) != 1 || !strings.Contains(got, `"id":"3"`) {
		t.Fatal(got)
	}
	s.call("update_stub_mapping", map[string]any{"mockApiId": "4", "stubId": "3", "stubJson": string(result.Mappings[0])}, false)
	s.call("update_stub_mapping", map[string]any{"mockApiId": "4", "stubId": "8", "stubJson": string(result.Mappings[0])}, true)
	s.call("update_stub_mapping", map[string]any{"mockApiId": "4", "stubId": "3", "stubJson": bundle}, true)
	if got := s.call("search_stub_mappings", map[string]any{"mockApiId": "4", "url": "x=one"}, false); !strings.Contains(got, `"id":"9"`) {
		t.Fatal(got)
	}
	if got := s.call("search_stub_mappings", map[string]any{"mockApiId": "4", "page": 2, "limit": 1}, false); !strings.Contains(got, `"unsupported":[{"id":"7"`) {
		t.Fatal(got)
	}
	s.call("delete_stub_mapping", map[string]any{"mockApiId": "4", "stubId": "3"}, false)
	if got := s.call("clear_mock_api", map[string]any{"mockApiId": "4"}, true); !strings.Contains(got, "changed") {
		t.Fatal(got)
	}
}

func TestMCPStubInputBoundaries(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("invalid input reached API", r.URL) })
	for _, id := range []string{"", "0", "-2", "1/stub", "../../other", "99999999999999999"} {
		s.call("search_stub_mappings", map[string]any{"mockApiId": id}, true)
		s.call("delete_stub_mapping", map[string]any{"mockApiId": "7", "stubId": id}, true)
	}
	s.call("search_stub_mappings", map[string]any{"mockApiId": "7", "name": "["}, true)
	s.call("search_stub_mappings", map[string]any{"mockApiId": "7", "responseStatus": 0}, true)
	s.call("import_stubs_to_mock_api", map[string]any{"mockApiId": "7", "stubsJson": "["}, true)
}
