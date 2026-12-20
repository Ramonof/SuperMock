package main

import (
	"context"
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
	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

type syncStore struct {
	capturedStubs
	race   bool
	writes int
}

func (s *syncStore) ReplaceWireMappings(_ context.Context, project int, stubs []models.RestStub, check func([]models.RestStub) error) ([]models.RestStub, error) {
	if s.race {
		s.saved[0].ResponseBody = "concurrent edit"
	}
	if err := check(s.saved); err != nil {
		return nil, err
	}
	s.saved = stubs
	s.writes++
	return s.saved, nil
}

func TestPushFromProfileWithRealMappingHandlers(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-secret")
	store := &syncStore{}
	svc := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ExportWireMock).Methods("GET")
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ReplaceWireMock).Methods("PUT")
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" || r.URL.Path != "/api/v1/projects/11/wiremock" {
			t.Error(r.URL.Path)
		}
		router.ServeHTTP(w, r)
	}))
	defer admin.Close()
	cfg := writeManifest(t, "api: "+admin.URL+"\nservices: {shop: {project: 8, type: unstructured}}")
	writeProfile(t, cfg, "services: {shop: {project: 11}}")
	command := func(action string, extra ...string) error {
		t.Helper()
		return runCommand(append([]string{"mock-apis", action, "shop", "--profile", "staging", "--config", cfg}, extra...), io.Discard, io.Discard)
	}
	if err := command("pull"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(cfg), "shop")
	save := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "stub-mappings.yaml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := command("push"); err == nil || store.writes != 0 {
		t.Fatal("empty mappings accepted")
	}
	const yaml = `mappings:
  - name: hello
    request: {method: GET, urlPath: /hello}
    response: {body: message}
`
	save(yaml)
	if err := command("push"); err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 1 || store.saved[0].ProjectId != 11 || store.saved[0].ResponseBody != "message" {
		t.Fatal(store.saved)
	}
	save(strings.Replace(yaml, "message", "updated", 1))
	if err := command("push"); err != nil || store.saved[0].ResponseBody != "updated" {
		t.Fatal(err, store.saved)
	}
	store.saved[0].ResponseBody = "remote"
	if err := command("push"); err == nil || store.writes != 2 || store.saved[0].ResponseBody != "remote" {
		t.Fatal("stale version accepted", err)
	}
	store.race = true
	if err := command("push", "--overwrite"); err == nil || !strings.Contains(err.Error(), "during push") || store.writes != 2 {
		t.Fatal("If-Match not enforced", err)
	}
	store.race = false
	if err := command("push", "--overwrite"); err != nil {
		t.Fatal(err)
	}
	save("mappings: []\n")
	if err := command("push", "--allow-empty"); err != nil || len(store.saved) != 0 {
		t.Fatal(err, store.saved)
	}
	version, err := os.ReadFile(filepath.Join(dir, mappingVersionName))
	if err != nil || strings.Contains(string(version), "test-secret") {
		t.Fatal("invalid version file", err)
	}
}

func TestPushChecksAllInputsBeforeWriting(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "token")
	var writes atomic.Int32
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			fmt.Fprint(w, `{"mappings":[]}`)
			return
		}
		writes.Add(1)
		if r.Method != "PUT" || r.URL.Path != "/api/v1/projects/99/wiremock" || r.Header.Get("If-Match") != mappingETag([]byte(`{"mappings":[]}`)) {
			t.Error(r.Method, r.URL.Path)
		}
		w.WriteHeader(204)
	}))
	defer admin.Close()
	cfg := writeManifest(t, "api: "+admin.URL+"\nservices: {a: {project: 1}, b: {project: 2}, c: {project: 1}, d: {project: 4, type: grpc}}")
	dir := filepath.Join(filepath.Dir(cfg), "a")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	save := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "stub-mappings.yaml"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) error {
		return runCommand(append([]string{"mock-apis", "push", "--config", cfg}, args...), io.Discard, io.Discard)
	}
	const valid = `{"mappings":[{"request":{"urlPath":"/hello"},"response":{"body":"hi"}}]}`
	save(valid)
	for _, args := range [][]string{{"a"}, {"a", "b", "--overwrite"}, {"a", "c", "--overwrite"}, {"a", "d", "--overwrite"}, {"--all", "--overwrite"}, {"a", "--to="}, {"a", "--to=99"}, {"a", "b", "--to=99", "--overwrite"}} {
		if err := run(args...); err == nil || writes.Load() != 0 {
			t.Fatal(args, err)
		}
	}
	for _, data := range []string{"mappings: []", "mappings: null", "mappings: [{}]\n---\n{}", "mappings: []\nextra: bad"} {
		save(data)
		if err := run("a", "--overwrite"); err == nil || writes.Load() != 0 {
			t.Fatal(data, err)
		}
	}
	save(valid)
	if err := run("a", "--overwrite", "--to=cloud:99"); err != nil || writes.Load() != 1 {
		t.Fatal(err, writes.Load())
	}
	if _, err := os.Stat(filepath.Join(dir, mappingVersionName)); !os.IsNotExist(err) {
		t.Fatal("alternate target changed default version")
	}
}

func TestPushBodyFilesThroughProjectAPI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-secret")
	store := &syncStore{}
	svc := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ExportWireMock).Methods("GET")
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ReplaceWireMock).Methods("PUT")
	admin := httptest.NewServer(router)
	defer admin.Close()
	cfg := writeManifest(t, "api: "+admin.URL+"\nservices: {shop: {project: 9, type: unstructured}}")
	dir := filepath.Join(filepath.Dir(cfg), "shop")
	run := func(action string) error {
		return runCommand([]string{"mock-apis", action, "shop", "--config", cfg}, io.Discard, io.Discard)
	}
	if err := run("pull"); err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "stub-mappings.yaml", filePlaybackBundle)
	writePlayback(t, dir, "__files/empty", "")
	writePlayback(t, dir, "__files/image.dat", "\x00\xfe\xff")
	for _, text := range []string{"first", "second"} {
		writePlayback(t, dir, "__files/nested/example.txt", text+" {{request.method}}")
		if err := run("push"); err != nil {
			t.Fatal(err)
		}
		byPath := map[string]models.RestStub{}
		for _, stub := range store.saved {
			if stub.RequestConditions == nil || stub.RequestConditions.URL == nil {
				t.Fatal("lost exact URL condition", stub)
			}
			byPath[stub.RequestConditions.URL.EqualTo] = stub
		}
		if len(store.saved) != 3 || byPath["/file"].Type != "template" || byPath["/file"].ResponseBody != text+" {{request.method}}" || byPath["/image"].Type != "base64" || byPath["/image"].ResponseBody != "AP7/" || byPath["/empty"].Type != "text" || byPath["/empty"].ResponseBody != "" {
			t.Fatal(store.saved)
		}
		raw, err := os.ReadFile(filepath.Join(dir, "stub-mappings.yaml"))
		if err != nil || string(raw) != filePlaybackBundle {
			t.Fatal("push rewrote local bundle", err)
		}
	}
	store.saved[0].ResponseBody = "remote"
	if err := run("push"); err == nil || store.writes != 2 {
		t.Fatal("stale push accepted", err)
	}
}

func TestPushBodyFilesPreflight(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-secret")
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); w.WriteHeader(500) }))
	defer server.Close()
	cfg := writeManifest(t, "api: "+server.URL+"\nservices:\n  a: {type: unstructured, project: 1}\n  b: {type: unstructured, project: 2}\n")
	root := filepath.Dir(cfg)
	writePlayback(t, root, "a/stub-mappings.yaml", playbackBody("first"))
	writePlayback(t, root, "b/stub-mappings.yaml", filePlaybackBundle)
	err := runCommand([]string{"mock-apis", "push", "--all", "--overwrite", "--config", cfg}, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "__files") || requests.Load() != 0 {
		t.Fatal("expected local preflight before all network requests", err, requests.Load())
	}
}

const selectedFileBundle = `mappings:
  - request: {method: GET, urlPath: /page}
    response:
      status: 200
      transformers: [response-template]
      bodyFileName: "pages/{{request.query.lang}}.txt"
      transformerParameters: {supermockFileNames: [pages/en.txt]}
  - request: {method: GET, urlPath: /raw}
    response:
      status: 200
      transformers: [response-template]
      transformerParameters: {disableBodyFileTemplating: true}
      bodyFileName: logo.bin
`

func selectedFileProject(t *testing.T, dir string) {
	t.Helper()
	writePlayback(t, dir, "stub-mappings.yaml", selectedFileBundle)
	writePlayback(t, dir, "__files/pages/en.txt", "Welcome {{request.query.name}}")
	writePlayback(t, dir, "__files/pages/private.txt", "confidential")
	writePlayback(t, dir, "__files/logo.bin", "\x00\xff{{request.method}}")
}

func TestPushSelectedFilesThroughProjectAPI(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-secret")
	store := &syncStore{}
	svc := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ExportWireMock).Methods("GET")
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", svc.ReplaceWireMock).Methods("PUT")
	admin := httptest.NewServer(router)
	defer admin.Close()
	manifest := "api: " + admin.URL + "\nservices: {shop: {project: 9, type: unstructured, port: -1}}"
	run := func(cfg, action string) {
		t.Helper()
		if err := runCommand([]string{"mock-apis", action, "shop", "--config", cfg}, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	cfg := writeManifest(t, manifest)
	run(cfg, "pull")
	dir := filepath.Dir(cfg)
	selectedFileProject(t, filepath.Join(dir, "shop"))
	run(cfg, "push")
	if len(store.saved) != 2 || store.saved[0].Type != "file-template" || strings.Contains(store.saved[0].ResponseBody, "private") {
		t.Fatal(store.saved)
	}
	other := writeManifest(t, manifest)
	run(other, "pull")
	run(other, "push")
	if store.writes != 2 {
		t.Fatal(store.writes)
	}
	for _, folder := range []string{dir, filepath.Dir(other)} {
		writePlayback(t, folder, "wiremock.yaml", manifest)
		urls := startPlayback(t, 1, "--wiremock-dir", folder)
		base := urls["shop"]
		if got := playbackRequest(t, "GET", base+"/page?lang=en&name=Lee", "", 200); got != "Welcome Lee" {
			t.Fatal(got)
		}
		playbackRequest(t, "GET", base+"/page?lang=private", "", 500)
		if got := playbackRequest(t, "GET", base+"/raw", "", 200); got != "\x00\xff{{request.method}}" {
			t.Fatal(got)
		}
	}
}

func TestPublishedFileSelectionValidation(t *testing.T) {
	dir := t.TempDir()
	selectedFileProject(t, dir)
	for _, invalid := range []string{
		"{}", "{supermockFileNames: []}", "{supermockFileNames: null}", "{supermockFileNames: [pages/en.txt, pages/en.txt]}",
		"{supermockFileNames: [pages/missing.txt]}", "{supermockFileNames: [pages/../logo.bin]}",
		"{supermockBodyFiles: {logo.bin: YQ==}}", "{supermockBodyFiles: null}", "{supermockBodyFiles: {pages/en.txt: null}}",
		"{supermockFileNames: [pages/en.txt], supermockBodyFiles: {pages/en.txt: YQ==}}",
	} {
		writePlayback(t, dir, "stub-mappings.yaml", strings.Replace(selectedFileBundle, "{supermockFileNames: [pages/en.txt]}", invalid, 1))
		if _, err := readPublishedBundle(dir, false); err == nil {
			t.Error("accepted", invalid)
		}
	}
}

func TestImportSelectedFilesFromFolder(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "mappings/page.json", `{"request":{"method":"GET","urlPath":"/page"},"response":{"status":200,"transformers":["response-template"],"bodyFileName":"pages/{{request.query.lang}}.txt","transformerParameters":{"supermockFileNames":["pages/en.txt"]}}}`)
	writePlayback(t, dir, "__files/pages/en.txt", "hello")
	writePlayback(t, dir, "__files/pages/private.txt", "secret")
	mappings, err := readImportDirectory(dir)
	if err != nil || len(mappings) != 1 {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "__files/pages/en.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := readImportDirectory(dir); err == nil {
		t.Fatal("missing selected file")
	}
}
