package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPushNewLeavesConfigAndSourceProjectUnchanged(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "new-project-test")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/projects/from-wiremock" || r.URL.Query().Get("name") != "A & Б" || len(r.URL.Query()) != 1 || r.Header.Get("Authorization") != "Bearer new-project-test" {
			t.Error("unexpected create request", r.URL)
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || string(data) != `{"mappings":[]}` {
			t.Error(err, string(data))
		}
		if requests.Add(1) > 1 {
			http.Error(w, "conflict", 409)
			return
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":47,"name":"A & Б","imported":0}`)
	}))
	defer server.Close()
	base := "api: " + server.URL + "\nservices: {one: {name: 'A & Б', project: 3}, two: {project: 4}}"
	cfg := writeManifest(t, base)
	dir := filepath.Join(filepath.Dir(cfg), "one")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stub-mappings.yaml"), []byte("mappings: []"), 0600); err != nil {
		t.Fatal(err)
	}
	version := filepath.Join(dir, mappingVersionName)
	if err := os.WriteFile(version, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	args := []string{"mock-apis", "push", "--config", cfg, "--to=cloud:new", "one"}
	if err := runCommand(append(args, "two"), &output, io.Discard); err == nil || requests.Load() != 0 {
		t.Fatal("multiple services sent", err)
	}
	if err := runCommand(args, &output, io.Discard); err != nil || !strings.Contains(output.String(), "project 47") {
		t.Fatal(err, output.String())
	}
	if err := runCommand(args, &output, io.Discard); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatal("conflict hidden", err)
	}
	for path, want := range map[string]string{cfg: base, version: "existing"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatal(path, err)
		}
	}
}
