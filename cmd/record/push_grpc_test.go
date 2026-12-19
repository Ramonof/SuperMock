package main

import (
	"context"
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
	"SuperStub/internal/grpcschema"
)

const publishedHealth = `[{"name":"ready","path":"grpc.health.v1.Health.Check","response_body":"{\"status\":\"SERVING\"}"}]`

func TestPushGRPCAndHTTPInSingleRequest(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "grpc-publish")
	desc := healthFixture(t, t.TempDir())
	stub := models.GrpcStub{ID: 42, ProjectId: 9, Name: "ready", Path: "grpc.health.v1.Health.Check", ResponseBody: `{"status":"SERVING"}`}
	original, err := grpcschema.ProjectTag([]byte(desc), []models.GrpcStub{stub})
	if err != nil {
		t.Fatal(err)
	}
	var changed, conflict atomic.Bool
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer grpc-publish" {
			t.Error("auth")
		}
		active := stub
		if changed.Load() {
			active.Name = "different"
		}
		if r.Method == "GET" {
			switch strings.TrimPrefix(r.URL.Path, "/api/v1/projects/9/") {
			case "grpc/stub":
				json.NewEncoder(w).Encode([]models.GrpcStub{active})
			case "grpc/descriptor-set":
				io.WriteString(w, desc)
			case "wiremock":
				io.WriteString(w, firstPushBundle)
			default:
				t.Error(r.URL)
				http.NotFound(w, r)
			}
			return
		}
		writes.Add(1)
		var body models.WireProjectUpload
		if r.Method != "PUT" || r.Header.Get("Content-Type") != models.WireProjectMediaType || json.NewDecoder(r.Body).Decode(&body) != nil || body.GRPC == nil {
			t.Error("invalid upload")
			w.WriteHeader(400)
			return
		}
		tag, _ := grpcschema.ProjectTag([]byte(desc), []models.GrpcStub{active})
		if body.GRPC.IfMatch != tag || string(body.GRPC.Descriptor) != desc || len(body.GRPC.Stubs) != 1 {
			t.Error("lost descriptor or wrong tag")
		}
		if r.Header.Get("If-Match") != mappingETag([]byte(firstPushBundle)) || string(body.HTTP) != firstPushBundle {
			t.Error("lost HTTP bundle or version", string(body.HTTP))
		}
		if conflict.Load() {
			w.WriteHeader(412)
			return
		}
		w.Header().Set("X-SuperMock-Mappings-Version", mappingETag([]byte(firstPushBundle)))
		w.Header().Set("X-SuperMock-GRPC-Version", tag)
		w.WriteHeader(204)
	}))
	defer server.Close()
	cfg := writeManifest(t, "api: "+server.URL+"\nservices:\n  api: {type: Unstructured, project: 9}\n  health: {type: gRPC, project: 9}\n")
	run := func(action string, args ...string) error {
		return runCommand(append([]string{"mock-apis", action, "--config", cfg}, args...), io.Discard, io.Discard)
	}
	if err := run("pull", "--all"); err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]string{{"api", "health"}, {"health", "api"}} {
		if err := run("push", order...); err != nil {
			t.Fatal(err)
		}
	}
	if writes.Load() != 2 {
		t.Fatal("expected one PUT per push", writes.Load())
	}
	changed.Store(true)
	if err := run("push", "--all"); err == nil || writes.Load() != 2 {
		t.Fatal("stale rules published", err)
	}
	conflict.Store(true)
	if err := run("push", "--all", "--overwrite"); err == nil || writes.Load() != 3 {
		t.Fatal("concurrent change ignored", err)
	}
	path := filepath.Join(filepath.Dir(cfg), "health", grpcVersionName)
	var version mappingVersion
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &version) != nil || version.Tag != original {
		t.Fatal(err, string(data))
	}
	conflict.Store(false)
	if err := run("push", "--all", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	if err := run("push", "--all"); err != nil || writes.Load() != 5 {
		t.Fatal(err, writes.Load())
	}
}

func TestPushGRPCValidation(t *testing.T) {
	dir := t.TempDir()
	healthFixture(t, dir)
	path := filepath.Join(dir, "health")
	for _, data := range []string{`null`, `[]`, publishedHealth + "[]", strings.Replace(publishedHealth, "ready", "", 1), strings.Replace(publishedHealth, "SERVING", "BAD", 1), strings.Replace(publishedHealth, "Health.Check", "Health.Watch", 1), strings.Replace(publishedHealth, `"name"`, `"extra":null,"name"`, 1)} {
		writePlayback(t, path, "grpc-stubs.json", data)
		if _, _, err := readLocalUpload(path, "health", "gRPC", false); err == nil {
			t.Fatal(data)
		}
	}
	writePlayback(t, path, "grpc-stubs.json", "[]")
	if _, _, err := readLocalUpload(path, "health", "gRPC", true); err != nil {
		t.Fatal(err)
	}
	writePlayback(t, path, "grpc.dsc", "bad")
	if _, _, err := readLocalUpload(path, "health", "gRPC", true); err == nil {
		t.Fatal("invalid descriptor")
	}
}

func checkPublishedGRPC(t *testing.T, api, name, httpID string) {
	t.Helper()
	client, err := newAdminClient(api)
	if err != nil {
		t.Fatal(err)
	}
	check := func(id, want string) {
		t.Helper()
		var reply struct {
			Code   int
			Reason string
			Body   struct{ Status string }
		}
		err := client.requestWithType(context.Background(), "POST", "/projects/"+id+"/grpc/request", []byte(`{"method":"grpc.health.v1.Health.Check","body":{}}`), "application/json", &reply)
		if err != nil || reply.Code != 0 || reply.Body.Status != want {
			t.Fatal("published gRPC call", id, reply, err)
		}
	}
	dir := t.TempDir()
	healthFixture(t, dir)
	writePlayback(t, dir, "health/grpc-stubs.json", publishedHealth)
	writePlayback(t, dir, "wiremock.yaml", fmt.Sprintf("api: %s\nservices:\n  health: {name: %s, type: gRPC, port: -1}\n", api, name))
	sync := func(action string, args ...string) {
		t.Helper()
		if err := runCommand(append([]string{"mock-apis", action, "--wiremock-dir", dir}, args...), io.Discard, io.Discard); err != nil {
			t.Fatal(action, args, err)
		}
	}
	sync("push", "health")
	manifest, err := loadRecorderManifest(filepath.Join(dir, "wiremock.yaml"), "")
	if err != nil {
		t.Fatal(err)
	}
	id := manifest.Services["health"].CloudID
	check(id, "SERVING")
	writePlayback(t, dir, "health/grpc-stubs.json", strings.Replace(publishedHealth, "SERVING", "NOT_SERVING", 1))
	sync("push", "health")
	check(id, "NOT_SERVING")
	sync("push", "health", "--to=cloud:"+httpID, "--overwrite")
	check(httpID, "NOT_SERVING")
	sync("pull", httpID)
	sync("push", "api-"+httpID+"-grpc", "api-"+httpID)
	check(httpID, "NOT_SERVING")
	if got := playbackRequest(t, "GET", api+"/projects/"+httpID+"/hello", "", 200); got != "ok" {
		t.Fatal(got)
	}
	if err = runCommand([]string{"mock-apis", "delete", id, "--force", "--api", api}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}
