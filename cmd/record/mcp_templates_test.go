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
		if r.Method != "GET" || r.RequestURI != "/api/v1/api-templates" {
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
