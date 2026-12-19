package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPullSelectedEnvironmentAndInto(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "secret-for-admin")
	const mappings = `{"mappings":[{"request":{"url":"/a"},"response":{"jsonBody":{"id":9007199254740993,"name":"{{request.method}}"}}}]}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer secret-for-admin" {
			t.Error("admin request invalid")
		}
		switch r.URL.Path {
		case "/api/v1/projects/12/wiremock", "/api/v1/projects/13/wiremock":
			fmt.Fprint(w, mappings)
		case "/api/v1/projects/12/openapi-contract":
			fmt.Fprint(w, "openapi: 3.0.1\n")
		case "/api/v1/projects/13/graphql-schema":
			fmt.Fprint(w, "type Query { hello: String }")
		case "/api/v1/projects/56/wiremock":
			fmt.Fprint(w, `{"mappings":[]}`)
		case "/api/v1/projects/56/openapi-contract":
			w.WriteHeader(204)
		default:
			t.Error(r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	base := "api: " + server.URL + "\nservices:\n  shop: {type: REST, target: 'https://example.org', path: ./local/shop, project: 7}\n  query: {type: GraphQL, target: 'https://example.net', cloud_id: 8}\n"
	cfg := writeManifest(t, base)
	writeProfile(t, cfg, "services: {shop: {cloud_id: 12}, query: {project: 13}}")
	pull := func(args ...string) error {
		return runCommand(append([]string{"mock-apis", "pull", "--config", cfg}, args...), io.Discard, io.Discard)
	}
	if err := pull("--all", "--profile", "staging"); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(cfg)
	check := func(file, expected string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, file))
		if err != nil || string(data) != expected {
			t.Fatal(file, string(data), err)
		}
	}
	check("record.yaml", base)
	check("local/shop/stub-mappings.yaml", mappings)
	check("local/shop/openapi.yaml", "openapi: 3.0.1\n")
	check("query/stub-mappings.yaml", mappings)
	check("query/schema.graphql", "type Query { hello: String }")
	if err := pull("shop", "--profile", "staging"); err == nil {
		t.Fatal("overwrote without flag")
	}
	if err := pull("query", "shop", "--profile=staging", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	if err := pull("56", "--into=shop", "--overwrite"); err == nil || !strings.Contains(err.Error(), "no remote document") {
		t.Fatal(err)
	}
	check("local/shop/stub-mappings.yaml", mappings)
	if err := os.Rename(filepath.Join(root, "local", "shop", "openapi.yaml"), filepath.Join(root, "backup.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := pull("56", "--into=shop", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	check("local/shop/stub-mappings.yaml", `{"mappings":[]}`)
	check("record.yaml", base)
	if _, err := parseServices([]string{"many", "--config", cfg}, io.Discard); err != nil {
		t.Fatal(err)
	}
}

func TestPullValidatesBeforeWriting(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "pull-token")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects/1/wiremock":
			fmt.Fprint(w, `{"mappings":[]}`)
		case "/api/v1/projects/2/wiremock":
			http.Error(w, "pull-token", 403)
		case "/api/v1/projects/3/wiremock":
			fmt.Fprint(w, `{"mappings":null}`)
		case "/api/v1/projects/4/wiremock":
			http.Redirect(w, r, "/api/v1/projects/1/wiremock", 307)
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer server.Close()
	cfg := writeManifest(t, "api: "+server.URL+`
services:
  a: {project: 1, type: unstructured}
  b: {project: 2, type: unstructured}
  c: {project: 3, type: unstructured}
  d: {project: 4, type: unstructured}
  sibling: {project: 1, type: unstructured, path: ../outside}
  collision: {project: 1, type: unstructured, path: ./a}
  self: {project: 1, type: unstructured, path: .}
  missing: {type: REST}
`)
	for _, args := range [][]string{
		{}, {"--all", "a"}, {"a", "b"}, {"a", "c"}, {"a", "d"}, {"a", "collision"}, {"a", "a"}, {"absent"}, {"missing"}, {"sibling"}, {"self"},
		{"--profile", "../other", "a"}, {"--profile=", "a"}, {"--into=", "a"}, {"--into", "a", "--profile", "staging", "1"}, {"--into", "a", "1", "2"},
	} {
		err := runCommand(append([]string{"mock-apis", "pull", "--config", cfg}, args...), io.Discard, io.Discard)
		if err == nil || strings.Contains(err.Error(), "pull-token") {
			t.Fatal(args, err)
		}
		files, err := os.ReadDir(filepath.Dir(cfg))
		if err != nil || len(files) != 1 {
			t.Fatal(args, files, err)
		}
	}
}
