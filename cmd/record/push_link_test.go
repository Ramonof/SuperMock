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

const firstPushBundle = `{"mappings":[{"name":"hello","request":{"method":"GET","urlPath":"/hello"},"response":{"body":"ok"}}]}`

func writePushService(t *testing.T, config, key string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(config), key)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stub-mappings.yaml"), []byte(firstPushBundle), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPushAutomaticallyLinksMultipleProjects(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-token")
	for _, profile := range []string{"", "staging"} {
		t.Run("profile-"+profile, func(t *testing.T) {
			var creates, updates atomic.Int32
			var stale atomic.Bool
			version := mappingETag([]byte(firstPushBundle))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-token" {
					t.Error("wrong token")
				}
				switch r.Method {
				case "POST":
					if r.URL.Path != "/api/v1/projects/from-wiremock" {
						t.Error(r.URL)
					}
					name := r.URL.Query().Get("name")
					id := map[string]int{"Shop API": 17, "two": 18}[name]
					creates.Add(1)
					w.Header().Set("X-SuperMock-Mappings-Version", version)
					w.WriteHeader(201)
					fmt.Fprintf(w, `{"id":%d,"name":%q,"imported":1}`, id, name)
				case "GET":
					if stale.Load() && strings.HasSuffix(r.URL.Path, "/18/wiremock") {
						fmt.Fprint(w, `{"mappings":[]}`)
						return
					}
					fmt.Fprint(w, firstPushBundle)
				case "PUT":
					if r.Header.Get("If-Match") != version {
						t.Error("lost version")
					}
					updates.Add(1)
					w.Header().Set("X-SuperMock-Mappings-Version", version)
					w.WriteHeader(204)
				default:
					t.Error(r.Method)
				}
			}))
			defer server.Close()
			base := "# keep\napi: " + server.URL + "\nservices:\n  one: {name: Shop API, port: 8123}\n  two: {}\n"
			config := writeManifest(t, base)
			args := []string{"mock-apis", "push", "--all", "--config", config}
			if profile != "" {
				writeProfile(t, config, "# QA settings\nservices: {one: {port: 9001}, two: {}}")
				args = append(args, "-p", profile)
			}
			for _, key := range []string{"one", "two"} {
				writePushService(t, config, key)
			}
			push := func() error { return runCommand(args, io.Discard, io.Discard) }
			if err := push(); err != nil {
				t.Fatal(err)
			}
			m, err := loadRecorderManifest(config, profile)
			if err != nil || m.Services["one"].Project != 17 || m.Services["two"].Project != 18 {
				t.Fatal(m, err)
			}
			data, err := os.ReadFile(config)
			if err != nil || !strings.Contains(string(data), "# keep") || profile != "" && string(data) != base || strings.Contains(string(data), "test-token") {
				t.Fatal(string(data), err)
			}
			if err = push(); err != nil || creates.Load() != 2 || updates.Load() != 2 {
				t.Fatal(creates.Load(), updates.Load(), err)
			}
			stale.Store(true)
			if err = push(); err == nil || updates.Load() != 2 || creates.Load() != 2 {
				t.Fatal("stale remote was accepted", err)
			}
		})
	}
}

func TestPushLinkPartialFailureAndRecovery(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-token")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "POST" {
			t.Error(r.Method)
		}
		if r.URL.Query().Get("name") == "b" {
			http.Error(w, "private", 409)
			return
		}
		w.Header().Set("X-SuperMock-Mappings-Version", mappingETag([]byte(firstPushBundle)))
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":41,"name":"a","imported":1}`)
	}))
	defer server.Close()
	cfg := writeManifest(t, "api: "+server.URL+"\nservices: {a: {}, b: {}}")
	run := func() error {
		return runCommand([]string{"mock-apis", "push", "--config", cfg, "--all"}, io.Discard, io.Discard)
	}
	writePushService(t, cfg, "a")
	if err := run(); err == nil || requests.Load() != 0 {
		t.Fatal("incomplete batch sent", err)
	}
	writePushService(t, cfg, "b")
	if err := run(); err == nil || !strings.Contains(err.Error(), "409") || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	m, err := loadRecorderManifest(cfg, "")
	if err != nil || m.Services["a"].Project != 41 || m.Services["b"].Project != 0 || requests.Load() != 2 {
		t.Fatal(m, err)
	}
}

func TestPushLinkConcurrentManifestChange(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-token")
	dir := t.TempDir()
	cfg := filepath.Join(dir, "wiremock.yaml")
	const changed = "services: {a: {name: edited}}\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.WriteFile(cfg, []byte(changed), 0600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"id":47,"name":"a","imported":1}`)
	}))
	defer server.Close()
	if err := os.WriteFile(cfg, []byte("api: "+server.URL+"\nservices: {a: {}}"), 0600); err != nil {
		t.Fatal(err)
	}
	writePushService(t, cfg, "a")
	err := runCommand([]string{"mock-apis", "push", "--wiremock-dir", dir, "a"}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cloud_id to 47") {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(cfg); err != nil || string(data) != changed {
		t.Fatal(string(data), err)
	}
}
