package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestPushDocumentsPreflightAndVersioning(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "document-test")
	const oldAPI = "openapi: 3.0.2\n"
	const newAPI = "openapi: 3.0.3\n"
	const oldGraph = "type Query { one: Int }"
	const newGraph = "type Query { two: Int }"
	var changed, conflict atomic.Bool
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer document-test" {
			t.Error("missing authorization")
		}
		id, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/api/v1/projects/"), "/")
		graph := oldGraph
		if changed.Load() {
			graph = "type Query { remote: Int }"
		}
		if r.Method == "GET" {
			switch path {
			case "wiremock":
				fmt.Fprint(w, firstPushBundle)
			case "openapi-contract":
				fmt.Fprint(w, oldAPI)
			case "graphql-schema":
				fmt.Fprint(w, graph)
			default:
				t.Error(path)
				http.NotFound(w, r)
			}
			return
		}
		writes.Add(1)
		var bundle struct {
			Mappings  []json.RawMessage    `json:"mappings"`
			Documents models.WireDocuments `json:"documents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&bundle); err != nil || len(bundle.Mappings) != 1 {
			t.Error(err)
		}
		if id == "from-wiremock" {
			if r.Method != "POST" || bundle.Documents.GraphQL == nil || bundle.Documents.GraphQL.IfMatch != "" || string(bundle.Documents.GraphQL.Data) != newGraph {
				t.Error("new project documents", bundle)
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"name":"b","id":20,"imported":1}`)
			return
		}
		if r.Method != "PUT" || path != "wiremock" || r.Header.Get("If-Match") != mappingETag([]byte(firstPushBundle)) {
			t.Error("unexpected write", r.URL)
		}
		doc := bundle.Documents.OpenAPI
		want, old := newAPI, oldAPI
		if id == "2" {
			doc = bundle.Documents.GraphQL
			want, old = newGraph, graph
		}
		if doc == nil || string(doc.Data) != want || doc.IfMatch != models.WireDocumentTag([]byte(old)) {
			t.Error("unexpected document", doc, want)
		}
		if conflict.Load() {
			w.WriteHeader(412)
			return
		}
		w.Header().Set("X-SuperMock-Mappings-Version", mappingETag([]byte(firstPushBundle)))
		w.WriteHeader(204)
	}))
	defer server.Close()
	cfg := writeManifest(t, "api: "+server.URL+"\nservices:\n  a: {project: 1, type: REST}\n  b: {project: 2, type: GraphQL}\n")
	cmd := func(action string, args ...string) error {
		return runCommand(append([]string{"mock-apis", action, "--config", cfg}, args...), io.Discard, io.Discard)
	}
	if err := cmd("pull", "--all"); err != nil {
		t.Fatal(err)
	}
	root := filepath.Dir(cfg)
	writePlayback(t, root, "a/openapi.yaml", newAPI)
	writePlayback(t, root, "b/schema.graphql", newGraph)
	changed.Store(true)
	if err := cmd("push", "--all"); err == nil || !strings.Contains(err.Error(), "schema.graphql") || writes.Load() != 0 {
		t.Fatal(err, writes.Load())
	}
	conflict.Store(true)
	if err := cmd("push", "b", "--overwrite"); err == nil || !strings.Contains(err.Error(), "during push") || writes.Load() != 1 {
		t.Fatal(err)
	}
	check := func(key, name, body string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, key, mappingVersionName))
		var v mappingVersion
		if err != nil || json.Unmarshal(data, &v) != nil || v.Documents[name] != models.WireDocumentTag([]byte(body)) || strings.Contains(string(data), body) {
			t.Fatal(string(data), err)
		}
	}
	check("b", "schema.graphql", oldGraph)
	conflict.Store(false)
	if err := cmd("push", "--all", "--overwrite"); err != nil || writes.Load() != 3 {
		t.Fatal(err, writes.Load())
	}
	check("b", "schema.graphql", newGraph)
	check("a", "openapi.yaml", newAPI)
	if err := cmd("push", "b", "--to=cloud:new"); err != nil || writes.Load() != 4 {
		t.Fatal(err, writes.Load())
	}
	check("b", "schema.graphql", newGraph)
}

func TestPushDocumentFilesAreOptionalAndBounded(t *testing.T) {
	dir := t.TempDir()
	if files, err := localDocuments(dir, "REST"); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
	writePlayback(t, dir, "schema.graphql", "type Query { greeting: String }")
	writePlayback(t, dir, "openapi.yaml", "openapi: 3.0.3\n")
	for kind, n := range map[string]int{"REST": 1, "HTTP": 1, "GraphQL": 2, "Unstructured": 0} {
		if files, err := localDocuments(dir, kind); err != nil || len(files) != n {
			t.Fatal(kind, files, err)
		}
	}
	for _, bad := range []string{" ", "\x00", "\xff", strings.Repeat("x", documentLimit+1)} {
		writePlayback(t, dir, "openapi.yaml", bad)
		if _, err := localDocuments(dir, "REST"); err == nil {
			t.Fatal("invalid local document accepted")
		}
	}
}
