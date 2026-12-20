package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestTemplatesListCLI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "example")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.RequestURI != "/api/v1/api-templates?includeBuiltins=true" || r.Header.Get("Authorization") != "Bearer example" {
			t.Error(r.Method, r.RequestURI)
		}
		fmt.Fprint(w, `{"templates":[{"slug":"workspace","name":"Счета\u001b","count":2,"digest":"first","mappings":["private"]},{"slug":"builtin.resend","name":"Resend","tags":["СЧЕТА"],"count":3,"digest":"second"},{"slug":"demo","name":"Other"}]}`)
	}))
	defer server.Close()
	args := []string{"templates", "list", "--api", server.URL, "--query=счета", "--limit=1"}
	var out strings.Builder
	if err := runCommand(args, &out, io.Discard); err != nil || strings.Join(strings.Fields(out.String()), " ") != "SLUG NAME STUBS DIGEST workspace Счета 2 first Showing 1 of 2 (page 1)" {
		t.Fatal(err, out.String())
	}
	out.Reset()
	if err := runCommand(append(args, "--page=2", "-o", "json"), &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var result struct {
		templateResults
		Page, Limit int
	}
	if json.Unmarshal([]byte(out.String()), &result) != nil || result.Total != 2 || result.Page != 2 || result.Limit != 1 || len(result.Templates) != 1 || result.Templates[0].Slug != "builtin.resend" || result.Templates[0].Digest != "second" {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := runCommand(append(args, "--page=30", "--output=json"), &out, io.Discard); err != nil || !strings.Contains(out.String(), `"templates":[]`) {
		t.Fatal(err, out.String())
	}
}

func TestTemplatesListCLIValidation(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "example")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") }))
	defer server.Close()
	for _, bad := range []string{"--page=0", "--limit=-1", "--output=html", "unexpected"} {
		if err := runCommand([]string{"templates", "list", "--api", server.URL, bad}, io.Discard, io.Discard); err == nil {
			t.Error(bad)
		}
	}
}

func TestTemplatesCreateCLI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local")
	digest := strings.Repeat("4", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/api-templates/builtin.jira-cloud/projects" || r.Header.Get("Authorization") != "Bearer local" || len(r.URL.Query()) != 1 {
			t.Error(r.Method, r.URL)
		}
		var data map[string]string
		if json.NewDecoder(r.Body).Decode(&data) != nil || data["digest"] != digest || data["hostname"] != "support" {
			t.Error(data)
		}
		switch r.URL.Query().Get("name") {
		case "Tickets & Help":
			fmt.Fprint(w, `{"id":27,"name":"Tickets & Help","imported":3}`)
		case "stale":
			http.Error(w, "private", 412)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	args := []string{"templates", "create", "--api", server.URL, "--slug", "builtin.jira-cloud", "--hostname", "Support", "--digest", digest}
	var out strings.Builder
	if err := runCommand(append(args, "Tickets & Help"), &out, io.Discard); err != nil || !strings.Contains(out.String(), "3 stubs") || !strings.Contains(out.String(), "/projects/27") {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if err := runCommand(append(args, "stale"), &out, io.Discard); err == nil || !strings.Contains(err.Error(), "412") || strings.Contains(err.Error(), "private") || out.Len() != 0 {
		t.Fatal(out.String(), err)
	}
	for _, bad := range [][]string{nil, {"Extra", "Name"}, {"--digest=", "test"}, {"--slug=../sync", "test"}, {"--hostname=a.b", "test"}, {"--output=csv", "test"}} {
		if err := runCommand(append(args, bad...), io.Discard, io.Discard); err == nil {
			t.Error(bad)
		}
	}
}

func checkBuiltinTemplateCLI(t *testing.T, api, slug string, member *mcpTestSession) {
	t.Helper()
	var out strings.Builder
	if err := runCommand([]string{"templates", "list", "--api", api, "--query=builtin.tavily", "-o", "json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var catalogue models.TemplateCatalogue
	if json.Unmarshal([]byte(out.String()), &catalogue) != nil || len(catalogue.Templates) != 1 {
		t.Fatal(out.String())
	}
	item := catalogue.Templates[0]
	out.Reset()
	if err := runCommand([]string{"templates", "create", "Search " + slug, "--api", api, "--slug", item.Slug, "--digest", item.Digest, "--output=json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var project templateProject
	if json.Unmarshal([]byte(out.String()), &project) != nil || project.ID == "" || project.Imported != 3 {
		t.Fatal(out.String())
	}
	target := map[string]any{"mockApiId": project.ID}
	if got := member.call("search_stub_mappings", target, false); !strings.Contains(got, "/extract") {
		t.Fatal(got)
	}
	member.call("delete_mock_api", target, false)
}
