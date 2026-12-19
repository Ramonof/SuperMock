package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNestedListDefaults(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local")
	t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, `mock_apis:
  list: {output: json, query: shop, limit: 1}
data_sources:
  list: {output: json, query: inventory, page: 2, limit: 5}
`))
	t.Setenv("WMC_MOCK_APIS_LIST_LIMIT", "4")
	t.Setenv("WMC_DATA_SOURCES_LIST_PAGE", "3")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects":
			io.WriteString(w, `[{"id":2,"name":"shop"},{"id":3,"name":"other"}]`)
		case "/api/v1/data-sources":
			q := r.URL.Query()
			if q.Get("q") != "inventory" || q.Get("page") != "3" || q.Get("limit") != "5" {
				t.Error(q)
			}
			io.WriteString(w, `{"dataSources":[{"id":4,"name":"item","kind":"csv"}],"meta":{"page":3,"start":11,"end":11,"total":11,"totalPages":3}}`)
		default:
			t.Error(r.URL)
		}
	}))
	defer server.Close()
	run := func(group string, opts ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := runCommand(append([]string{group, "list", "--api", server.URL}, opts...), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	if got := run("mock-apis"); !strings.Contains(got, `"limit":4`) || !strings.Contains(got, "shop") || strings.Contains(got, "other") {
		t.Fatal(got)
	}
	if got := run("mock-apis", "-o", "text", "--query=other"); !strings.Contains(got, "Showing") || !strings.Contains(got, "other") || strings.Contains(got, "shop") {
		t.Fatal(got)
	}
	if got := run("data-sources"); !strings.Contains(got, `"dataSources"`) {
		t.Fatal(got)
	}
}

func TestNestedDocumentDefaults(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local")
	root := t.TempDir()
	output := filepath.Join(root, "contract.yaml")
	other := filepath.Join(root, "other.yaml")
	writePlayback(t, root, "values.yaml", "open_api:\n  pull:\n    file: '"+output+"'\n    overwrite: true\n  push: {watch: true}\n")
	t.Setenv("WMC_VALUES_CONFIG_FILE", filepath.Join(root, "values.yaml"))
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/projects/7/openapi-contract" {
			t.Error(r.Method, r.URL)
		}
		io.WriteString(w, "openapi: 3.0.3\n")
	}))
	defer api.Close()
	args := []string{"open-api", "pull", "7", "--api", api.URL}
	for _, params := range [][]string{args, append(args, "-f", other)} {
		if err := runCommand(params, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{output, other} {
		if data, err := os.ReadFile(path); err != nil || string(data) != "openapi: 3.0.3\n" {
			t.Fatal(path, err)
		}
	}
	if err := runCommand(args, io.Discard, io.Discard); err == nil {
		t.Fatal("values must not authorize overwriting local data")
	}
	err := runCommand([]string{"open-api", "push", "7"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "--watch requires") {
		t.Fatal(err)
	}
	err = runCommand([]string{"open-api", "push", "-w=false"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "one project number") {
		t.Fatal(err)
	}
}

func TestNestedInvalidDefaults(t *testing.T) {
	for _, tc := range []struct {
		config string
		args   []string
	}{
		{"mock_apis: {create: {type: []}}", []string{"mock-apis", "create", "test"}},
		{"mock_apis: {push: {profile: []}}", []string{"mock-apis", "push", "sales"}},
		{"mock_apis: {pull: {into: []}}", []string{"mock-apis", "pull", "1"}},
		{"data_sources: {push: {file: []}}", []string{"data-sources", "push", "1"}},
		{"graphql: {pull: {file: []}}", []string{"graphql", "pull", "1"}},
		{"environments: {create: {profile: []}}", []string{"environments", "create"}},
	} {
		t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, tc.config))
		if err := runCommand(tc.args, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "WMC_VALUES_CONFIG_FILE") {
			t.Fatal(tc.args, err)
		}
	}
}
