package main

import (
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

func TestSyncDirectoryAndProfile(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "sync-test")
	var puts atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/projects/42/wiremock" || r.Header.Get("Authorization") != "Bearer sync-test" {
			t.Error(r.URL)
		}
		const mappings = `{"mappings":[{"name":"local"}]}`
		switch r.Method {
		case "GET":
			fmt.Fprint(w, mappings)
		case "PUT":
			if r.Header.Get("If-Match") != mappingETag([]byte(mappings)) {
				t.Error("missing version")
			}
			puts.Add(1)
			w.Header().Set("X-SuperMock-Mappings-Version", mappingETag([]byte(mappings)))
			w.WriteHeader(204)
		default:
			t.Error(r.Method)
		}
	}))
	defer s.Close()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	}()
	write := func(file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	command := func(action string, options ...string) error {
		return runCommand(append([]string{"mock-apis", action, "shop"}, options...), io.Discard, io.Discard)
	}
	for _, dir := range []string{".wiremock", "custom dir"} {
		var args []string
		if dir != ".wiremock" {
			args = []string{"--wiremock-dir", dir}
		}
		write(filepath.Join(dir, "wiremock.yaml"), "api: "+s.URL+"\nservices: {shop: {type: Unstructured, cloud_id: '3'}}")
		write(filepath.Join(dir, "wiremock-dev.yaml"), "services: {shop: {cloud_id: '42'}}")
		if err := command("pull", append(args, "-p", "dev")...); err != nil {
			t.Fatal(err)
		}
		if err := command("push", append(args, "--profile=dev")...); err != nil {
			t.Fatal(err)
		}
	}
	if puts.Load() != 2 {
		t.Fatal(puts.Load())
	}
	write("record.yaml", "api: "+s.URL+"\nservices: {shop: {project: 42, type: Unstructured}}")
	for _, action := range []string{"pull", "push"} {
		if err := command(action); err == nil || !strings.Contains(err.Error(), "both") {
			t.Fatal(err)
		}
		for _, bad := range [][]string{{"--config="}, {"--wiremock-dir="}, {"--config=record.yaml", "--wiremock-dir=other"}, {"-p=dev", "--profile=other"}} {
			if err := command(action, bad...); err == nil {
				t.Fatal(action, bad)
			}
		}
	}
	if err := os.Remove(filepath.Join(".wiremock", "wiremock.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := command("pull"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join("shop", "stub-mappings.yaml")); err != nil {
		t.Fatal(err)
	}
}
