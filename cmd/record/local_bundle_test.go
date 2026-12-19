package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"SuperStub/internal/storage"
)

func TestRecordManyLocal(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "received "+r.URL.Path) }))
	defer up.Close()
	config := writeManifest(t, fmt.Sprintf("services:\n  active: {target: %s, path: mocks/active, project: 3}\n  forwarded: {target: %s, out: unused}\n", up.URL, up.URL))
	services, err := parseServices([]string{"many", "--local", "--config", config, "--include-services", "active", "--max-batch-requests", "3"}, io.Discard)
	if err != nil || len(services) != 2 {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(config), "mocks", "active")
	if services[0].project != 0 || services[0].api != "" || services[0].directory != dir || !services[0].bundle || !services[1].forwardOnly {
		t.Fatal(services)
	}
	for _, o := range services {
		handler, flush, err := o.handler(io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/one", "/two", "/one", "/three"} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || w.Body.String() != "received "+path {
				t.Fatal(w.Code, w.Body.String())
			}
		}
		if o.forwardOnly {
			continue
		}
		expectBundleSize(t, dir, 2)
		if err = flush(context.Background()); err != nil {
			t.Fatal(err)
		}
		expectBundleSize(t, dir, 3)
	}
	for _, name := range []string{"forwarded", "unused"} {
		if _, err = os.Stat(filepath.Join(filepath.Dir(config), name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("created output for excluded service", err)
		}
	}
}

func expectBundleSize(t *testing.T, dir string, want int) {
	t.Helper()
	data, err := readMappingBundle(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Mappings []json.RawMessage `json:"mappings"`
	}
	if err = json.Unmarshal(data, &bundle); err != nil || len(bundle.Mappings) != want {
		t.Fatalf("expected %d mappings: %s (%v)", want, data, err)
	}
}

func TestLocalRecordingPreservesMappings(t *testing.T) {
	for _, existing := range []string{
		"# hand-written\nmappings:\n  - name: old\n    metadata: {id: 9007199254740993}\n",
		`{"mappings":[{"name":"old","metadata":{"id":9007199254740993,"price":123.456789012345678901}}]}`,
	} {
		dir := t.TempDir()
		path := filepath.Join(dir, "stub-mappings.yaml")
		if err := os.WriteFile(path, []byte(existing), 0600); err != nil {
			t.Fatal(err)
		}
		save, err := localMappingSink(dir)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if err = save(ctx, "old", []byte(`{"name":"old","response":{"body":"bad"}}`)); !errors.Is(err, storage.ErrConflict) {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				name := fmt.Sprintf("entry-%d", i)
				if err := save(ctx, name, []byte(fmt.Sprintf(`{"name":%q,"response":{"body":"yes"}}`, name))); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		expectBundleSize(t, dir, 7)
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(data, []byte("9007199254740993")) || bytes.Contains(data, []byte("bad")) || strings.HasPrefix(existing, "#") && !bytes.Contains(data, []byte("# hand-written")) {
			t.Fatal(string(data), err)
		}
		if json.Valid([]byte(existing)) && (!json.Valid(data) || !bytes.Contains(data, []byte("123.456789012345678901"))) {
			t.Fatal("lost JSON precision", string(data))
		}
		if err = os.WriteFile(path+".lock", nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err = save(ctx, "locked", []byte(`{"name":"locked"}`)); err == nil {
			t.Fatal("ignored recording lock")
		}
		expectBundleSize(t, dir, 7)
	}
}

func TestLocalRecordingRejectsUnsafePathsAndInvalidFiles(t *testing.T) {
	for _, services := range []string{"one: {path: ../escape}", "one: {type: grpc, descriptor: grpc.dsc}", "one: {path: dir}\n  two: {path: dir}"} {
		config := writeManifest(t, "services:\n  "+strings.ReplaceAll(services, "{", "{target: 'http://localhost', ")+"\n")
		if _, err := parseServices([]string{"many", "--local", "--config", config}, io.Discard); err == nil {
			t.Fatal(services)
		}
	}
	for _, invalid := range []string{"mappings: [null]", "not: a bundle", "mappings: [", "mappings: []\n---\nmappings: []"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "stub-mappings.yaml")
		if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := localMappingSink(dir); err == nil {
			t.Fatal("accepted", invalid)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != invalid {
			t.Fatal("changed invalid bundle")
		}
	}
}
