package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
