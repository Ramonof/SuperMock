package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestCreateNewRecordingsReplayNewest(t *testing.T) {
	config := writeManifest(t, "import: {duplicatePolicy: create_new}\n")
	manifest := writeManifest(t, "services: {orders: {}}\n")
	options, err := parseOptions([]string{"https://example.org", "--to=local:orders", "--config", manifest, "--import-config-file", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	save, err := options.sink()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for i := range 7 {
		if err = save(ctx, "one", []byte(fmt.Sprintf(`{"name":"one","request":{"method":"GET","url":"/one"},"response":{"status":200,"body":"%d"}}`, i))); err != nil {
			t.Fatal(err)
		}
	}
	if err = save(ctx, "", []byte(`{"mappings":[{"name":"one","request":{"url":"/one","method":"GET"},"response":{"status":200,"body":"7"}},{"name":"one","request":{"method":"GET","url":"/one"},"response":{"status":200,"body":"8"}}]}`)); err != nil {
		t.Fatal(err)
	}
	expectBundleSize(t, options.directory, 9)
	service, store := importRecordedBundle(t, options.directory)
	if len(store.saved) != 9 {
		t.Fatal(len(store.saved))
	}
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/7/one", nil))
	if w.Code != 200 || w.Body.String() != "8" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func importRecordedBundle(t *testing.T, dir string) (*rest.Rest, *capturedStubs) {
	t.Helper()
	data, err := readMappingBundle(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	store := &capturedStubs{}
	service := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", service.ImportWireMock)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/projects/7/wiremock", bytes.NewReader(data)))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	return service, store
}

func TestCreateNewDoesNotWrapPriority(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stub-mappings.yaml")
	before := []byte(`{"mappings":[{"name":"a","request":{"url":"/one"},"priority":1},{"name":"b","request":{"url":"/one"},"priority":2147483647}]}`)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	save, err := localMappingSinkWithPolicy(dir, createNewDuplicates)
	if err != nil {
		t.Fatal(err)
	}
	if err = save(context.Background(), "one", []byte(`{"name":"one","request":{"url":"/one"},"response":{"status":200}}`)); err == nil {
		t.Fatal("accepted overflowing priority")
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed file", err)
	}
}
