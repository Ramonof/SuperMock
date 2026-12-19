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

	pb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func projectFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("SUPERMOCK_TOKEN", "test-project")
	dsc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(pb.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-project" {
			t.Error(r.URL)
		}
		path := strings.TrimPrefix(r.URL.Path, "/api/v1/")
		if id, ok := strings.CutPrefix(path, "mock-apis/"); ok {
			if id == "99" {
				http.Error(w, "test-project", 403)
				return
			}
			fmt.Fprintf(w, `{"mockApi":{"id":"%s","name":"../My API %s"}}`, id, id)
			return
		}
		id, resource, _ := strings.Cut(strings.TrimPrefix(path, "projects/"), "/")
		switch resource {
		case "wiremock":
			if id == "3" {
				fmt.Fprint(w, `{"mappings":[]}`)
				return
			}
			fmt.Fprintf(w, `{"mappings":[{"name":"hi","request":{"urlPath":"/hello","method":"GET"},"response":{"body":"hello %s"}}]}`, id)
		case "openapi-contract":
			if id == "1" {
				fmt.Fprint(w, "openapi: 3.0.1")
				return
			}
			w.WriteHeader(204)
		case "graphql-schema":
			if id == "2" {
				fmt.Fprint(w, "type Query { hello: String }")
				return
			}
			w.WriteHeader(204)
		case "grpc/stub":
			fmt.Fprint(w, "[]")
		case "grpc/descriptor-set":
			if id == "1" || id == "3" {
				w.Write(dsc)
				return
			}
			w.WriteHeader(204)
		default:
			t.Error(r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestPullProjectIDsCreateRunnableDirectory(t *testing.T) {
	api := projectFixture(t)
	dir := filepath.Join(t.TempDir(), ".wiremock")
	run := func(args ...string) error {
		return runCommand(append([]string{"mock-apis", "pull", "--wiremock-dir", dir}, args...), io.Discard, io.Discard)
	}
	if err := run("1", "2", "3", "--api", api); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "wiremock.yaml")
	m, err := loadRecorderManifest(config, "")
	if err != nil || m.API != api || len(m.Services) != 4 {
		t.Fatal(m, err)
	}
	ports := map[int]bool{}
	for name, kind := range map[string]string{"api-1": "REST", "api-1-grpc": "gRPC", "api-2": "GraphQL", "api-3-grpc": "gRPC"} {
		s := m.Services[name]
		if s.Type != kind || s.Path != name || s.CloudID == "" || s.Project == 0 || s.Port < 1 || ports[s.Port] {
			t.Fatal(name, s)
		}
		ports[s.Port] = true
	}
	for _, file := range []string{"api-1/openapi.yaml", "api-1/stub-mappings.version.json", "api-2/schema.graphql", "api-3-grpc/grpc.dsc"} {
		if _, err = os.Stat(filepath.Join(dir, file)); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(config)
	if err != nil || strings.Contains(string(original), "test-project") {
		t.Fatal("unexpected manifest", err)
	}
	if err = run("1"); err == nil {
		t.Fatal("overwrote local copy")
	}
	if err = run("1", "api-2", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(config)
	if err != nil || string(after) != string(original) {
		t.Fatal("re-pull changed manifest", err)
	}
	addresses := startPlayback(t, 4, "--wiremock-dir", dir)
	for _, id := range []string{"1", "2"} {
		if body := playbackRequest(t, "GET", addresses["../My API "+id]+"/hello", "", 200); body != "hello "+id {
			t.Fatal(body)
		}
	}
}

func TestPullProjectIDsValidateBeforePublishing(t *testing.T) {
	api := projectFixture(t)
	dir := t.TempDir()
	run := func(args ...string) error {
		return runCommand(append([]string{"mock-apis", "pull", "--wiremock-dir", dir, "--api", api}, args...), io.Discard, io.Discard)
	}
	for _, args := range [][]string{{"2", "99"}, {"2", "2"}, {"../2"}, {"0"}, {"2147483648"}, {"2", "--profile", "dev"}} {
		if err := run(args...); err == nil || strings.Contains(err.Error(), "test-project") {
			t.Fatal(args, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
	cfg := filepath.Join(dir, "wiremock.yaml")
	original := "# existing settings\napi: " + api + "\nservices:\n  old: {project: 8, port: 8001}\n"
	if err := os.WriteFile(cfg, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "api-4"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run("4", "--overwrite"); err == nil {
		t.Fatal("adopted existing directory")
	}
	if err := run("2"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(cfg)
	if err != nil || !strings.Contains(string(raw), "# existing settings") {
		t.Fatal(string(raw), err)
	}
	m, err := loadRecorderManifest(cfg, "")
	if err != nil || m.Services["old"].Project != 8 || m.Services["api-2"].Port == 8001 {
		t.Fatal(m, err)
	}
}

func TestPullByIDDoesNotRetargetIntoOrOverwriteConcurrentEdits(t *testing.T) {
	api := projectFixture(t)
	original := "api: " + api + "\nservices: {shop: {project: 2}}"
	cfg := writeManifest(t, original)
	if err := runCommand([]string{"mock-apis", "pull", "1", "--into=2", "--config", cfg}, io.Discard, io.Discard); err == nil {
		t.Fatal("--into must identify a local service by name")
	}
	e, err := newSyncEdit(cfg, []byte(original), api)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := e.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err = e.lock(); err == nil {
		t.Fatal("duplicate lock acquired")
	}
	changed := original + "\n# concurrent edit"
	if err = os.WriteFile(cfg, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	if err = e.save(); err == nil {
		t.Fatal("overwrote a concurrent edit")
	}
	if data, err := os.ReadFile(cfg); err != nil || string(data) != changed {
		t.Fatal(string(data), err)
	}
}
