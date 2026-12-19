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

func writeProfile(t *testing.T, config, body string) {
	t.Helper()
	path := filepath.Join(filepath.Dir(config), "record-staging.yaml")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRecordingProfileOverrides(t *testing.T) {
	cfg := writeManifest(t, `api: https://admin.example
global: {rewriteOriginHostname: false}
services:
  orders:
    name: Order API
    type: REST
    port: 8888
    cloud_id: 7
    originals: {default: 'https://prod.example', backup: 'https://backup.example'}
    ca: ca.pem
  billing: {type: gRPC, path: billing, out: billing-files, target: 'https://grpc.example'}
`)
	writeProfile(t, cfg, `services:
  orders: {port: 0, cloud_id: "11", originals: {default: 'https://stage.example'}, rewriteOriginHostname: true}
  billing: {project: 12}
`)
	base, err := parseServices([]string{"many", "--config", cfg}, io.Discard)
	if err != nil || len(base) != 2 || base[0].project != 7 || base[0].port != 8888 || base[0].target.URL != "https://prod.example" {
		t.Fatal(base, err)
	}
	m, err := loadRecorderManifest(cfg, "staging")
	if err != nil || m.Services["orders"].Originals["backup"] != "https://backup.example" {
		t.Fatal(m, err)
	}
	got, err := parseServices([]string{"many", "--config", cfg, "--profile", "staging", "--include-services", "orders"}, io.Discard)
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	billing, orders := got[0], got[1]
	if billing.project != 12 || billing.directory != "" || !billing.forwardOnly || billing.descriptor != filepath.Join(filepath.Dir(cfg), "billing", "grpc.dsc") || !billing.target.NoRewriteOriginHostname {
		t.Fatal(billing)
	}
	if orders.name != "orders" || orders.project != 11 || orders.api != "https://admin.example" || orders.target.URL != "https://stage.example" || orders.port != 0 || orders.target.NoRewriteOriginHostname || orders.target.CAFile != filepath.Join(filepath.Dir(cfg), "ca.pem") {
		t.Fatal(orders)
	}
}

func TestRecordingProfileSavesSelectedResponse(t *testing.T) {
	stage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/inventory" {
			t.Error(r.URL)
		}
		fmt.Fprint(w, "staging inventory")
	}))
	defer stage.Close()
	cfg := writeManifest(t, "services: {shop: {target: 'https://prod.invalid', project: 8}}")
	writeProfile(t, cfg, fmt.Sprintf("services: {shop: {originals: {default: '%s'}, out: fixtures, rewriteOriginHostname: false}}", stage.URL))
	got, err := parseServices([]string{"many", "--config", cfg, "--profile=staging"}, io.Discard)
	if err != nil || len(got) != 1 || got[0].project != 0 || !got[0].target.NoRewriteOriginHostname {
		t.Fatal(got, err)
	}
	handler, _, err := got[0].handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/inventory", nil))
	if w.Code != 200 || w.Body.String() != "staging inventory" {
		t.Fatal(w.Code, w.Body.String())
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(cfg), "fixtures", "*.json"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(data), "staging inventory") {
		t.Fatal(string(data), err)
	}
}

func TestRecordingProfileRejectsInvalidOverrides(t *testing.T) {
	cfg := writeManifest(t, "services: {x: {target: 'https://example.org', project: 7}, y: {target: 'https://example.net', out: y, port: 8089}}")
	parse := func(name string) error {
		_, err := parseServices([]string{"many", "--config", cfg, "--profile", name}, io.Discard)
		return err
	}
	if err := parse("staging"); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	writeProfile(t, cfg, "services: {x: {}, y: {}}")
	if err := parse("staging"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "../other", `..\other`, "/tmp/file", "bad profile", "x.yaml"} {
		if err := parse(name); err == nil || !strings.Contains(err.Error(), "profile name") {
			t.Error(name, err)
		}
	}
	for _, body := range []string{
		"services: {x: {}}", "services: {x: {}, y: {}, z: {}}", "services: {x: {}, z: {}}",
		"services: {x: null, y: {}}", "api: https://other.example\nservices: {x: {}, y: {}}",
		"services: {x: {}, y: {}}\n---\n{}",
	} {
		writeProfile(t, cfg, body)
		if err := parse("staging"); err == nil {
			t.Error(body)
		}
	}
	for _, field := range []string{"type: REST", "name: changed", "unknown: 1", "port: 8089", "port: -3", "cloud_id: abc", "cloud_id: 0", "project: 0", "project: 2, out: x", "cloud_id: 3, project: 4", "target: '', originals: {default: 'https://example.com'}", "target: ''", "project: null", "target: null", "port: 2, port: 3"} {
		writeProfile(t, cfg, "services: {x: {"+field+"}, y: {}}")
		if err := parse("staging"); err == nil {
			t.Error(field)
		}
	}
}
