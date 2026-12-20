package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestMCPTemplateSearch(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/api/v1/api-templates?includeBuiltins=true" {
			t.Error(r.Method, r.RequestURI)
		}
		fmt.Fprint(w, `{"templates":[
 {"slug":"one","name":"Платежи","description":"Payments","type":"rest","tags":["Bank","banking"],"digest":"abc","count":3,"hasLogo":true,"mappings":["hidden"],"logo":"hidden","openapi":"hidden"},
 {"slug":"other-bank","name":"Exchange","type":"graphql"},
 {"slug":"three","name":"Profile"}]}`)
	}, "--read-only")
	for _, tc := range []struct {
		query       string
		page, total int
		slug        string
	}{
		{"", 1, 3, "one"}, {"  ПЛАТЕЖи ", 1, 1, "one"}, {"YMENT", 1, 1, "one"}, {"BANK", 1, 2, "one"}, {"bank", 2, 2, "other-bank"}, {"GraphQL", 1, 1, "other-bank"}, {"other-", 1, 1, "other-bank"}, {"bank", 3, 2, ""}, {"nothing", 1, 0, ""},
	} {
		got := s.call("search_api_templates", map[string]any{"query": tc.query, "page": tc.page, "limit": 1}, false)
		var result struct {
			Templates []models.TemplateSummary
			Total     int
		}
		if json.Unmarshal([]byte(got), &result) != nil || result.Total != tc.total || result.Templates == nil || strings.Contains(got, "hidden") {
			t.Fatal(tc, got)
		}
		if tc.slug == "" {
			if len(result.Templates) != 0 {
				t.Fatal(tc, got)
			}
			continue
		}
		if len(result.Templates) != 1 || result.Templates[0].Slug != tc.slug {
			t.Fatal(tc, got)
		}
		if item := result.Templates[0]; tc.slug == "one" && (item.Count != 3 || item.Digest != "abc" || !item.HasLogo) {
			t.Fatal(got)
		}
	}
}
func TestMCPTemplateSearchErrors(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "sensitive detail", 403) })
	for _, param := range []string{"page", "limit"} {
		if got := s.call("search_api_templates", map[string]any{param: 0}, true); !strings.Contains(got, "positive") {
			t.Fatal(got)
		}
	}
	if got := s.call("search_api_templates", map[string]any{}, true); !strings.Contains(got, "403") || strings.Contains(got, "sensitive detail") {
		t.Fatal(got)
	}
}

func TestMCPTemplateCreation(t *testing.T) {
	const tool = "create_mock_api_from_template"
	digest := strings.Repeat("a", 64)
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/api-templates/bank_v2/projects" || len(r.URL.Query()) != 1 || r.Header.Get("Content-Type") != "application/json" {
			t.Error(r.Method, r.URL)
		}
		var body map[string]string
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["digest"] != digest {
			t.Error(body)
		}
		switch r.URL.Query().Get("name") {
		case "Bank & #1+П":
			if len(body) != 2 || body["hostname"] != "shop" {
				t.Error(body)
			}
			fmt.Fprint(w, `{"id":11,"name":"Bank & #1+П","imported":2,"extra":"hidden"}`)
		case "stale":
			if len(body) != 1 {
				t.Error(body)
			}
			http.Error(w, "sensitive", 412)
		case "bad":
			fmt.Fprint(w, `{"id":12,"name":"wrong","imported":1}`)
		default:
			t.Error("unexpected request", r.URL)
		}
	})
	args := map[string]any{"slug": "bank_v2", "digest": digest, "name": " Bank & #1+П ", "hostname": "Shop"}
	if got := s.call(tool, args, false); got != `{"id":"11","imported":2,"name":"Bank \u0026 #1+П"}` {
		t.Fatal(got)
	}
	delete(args, "hostname")
	args["name"] = "stale"
	if got := s.call(tool, args, true); !strings.Contains(got, "412") || strings.Contains(got, "sensitive") {
		t.Fatal(got)
	}
	args["name"] = "bad"
	if got := s.call(tool, args, true); !strings.Contains(got, "check project list") {
		t.Fatal(got)
	}
}

func TestMCPTemplateCreationValidation(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected API request", r.URL) })
	for key, values := range map[string][]string{
		"slug":     {"", "../sync", "builtin.", "builtin../sync", "builtin.one.two", "builtin./foo", "workspace.other", "one/two", "a%2fb", "a?name=x", strings.Repeat("a", 129)},
		"name":     {"  ", "A\nB", strings.Repeat("я", 257)},
		"digest":   {"", strings.Repeat("1", 63), strings.Repeat("x", 64)},
		"hostname": {"example.org", "-bad", " "},
	} {
		for _, bad := range values {
			args := map[string]any{"slug": "demo", "digest": strings.Repeat("0", 64), "name": "Example"}
			args[key] = bad
			s.call("create_mock_api_from_template", args, true)
		}
	}
}

func checkMCPTemplateCreation(t *testing.T, slug string, member *mcpTestSession) {
	t.Helper()
	got := member.call("search_api_templates", map[string]any{"query": slug}, false)
	var catalogue models.TemplateCatalogue
	if json.Unmarshal([]byte(got), &catalogue) != nil || len(catalogue.Templates) != 1 || catalogue.Templates[0].Slug != slug || catalogue.Templates[0].Count != 1 {
		t.Fatal(got)
	}
	args := map[string]any{"slug": slug, "name": "Copy & " + slug, "digest": strings.Repeat("0", 64), "hostname": slug}
	if got := member.call("create_mock_api_from_template", args, true); !strings.Contains(got, "412") {
		t.Fatal(got)
	}
	args["digest"] = catalogue.Templates[0].Digest
	got = member.call("create_mock_api_from_template", args, false)
	var project mockAPI
	if json.Unmarshal([]byte(got), &project) != nil || project.ID == "" || project.Name != args["name"] {
		t.Fatal(got)
	}
	target := map[string]any{"mockApiId": project.ID}
	if got := member.call("search_stub_mappings", target, false); !strings.Contains(got, "revised") {
		t.Fatal(got)
	}
	args["name"] = "Second copy " + slug
	if got := member.call("create_mock_api_from_template", args, true); !strings.Contains(got, "409") {
		t.Fatal(got)
	}
	member.call("delete_mock_api", target, false)

	got = member.call("search_api_templates", map[string]any{"query": "builtin.hugging-face"}, false)
	if json.Unmarshal([]byte(got), &catalogue) != nil || len(catalogue.Templates) != 1 || catalogue.Templates[0].Slug != "builtin.hugging-face" {
		t.Fatal(got)
	}
	example := catalogue.Templates[0]
	got = member.call("create_mock_api_from_template", map[string]any{"slug": example.Slug, "digest": example.Digest, "name": "Hub " + slug}, false)
	var copy mockAPI
	if json.Unmarshal([]byte(got), &copy) != nil || copy.ID == "" {
		t.Fatal(got)
	}
	target = map[string]any{"mockApiId": copy.ID}
	if got := member.call("search_stub_mappings", target, false); !strings.Contains(got, "ticket-classifier") {
		t.Fatal(got)
	}
	member.call("delete_mock_api", target, false)
}
