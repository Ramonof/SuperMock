package main

import (
	"bytes"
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
)

const templateContract = "openapi: 3.0.3\ninfo: {title: Template, version: '1'}\npaths:\n  /test:\n    get:\n      responses:\n        '202': {description: ready}\n"

func templateFixture(t *testing.T, slug string) string {
	t.Helper()
	root := t.TempDir()
	writePlayback(t, root, "wiremock.yaml", fmt.Sprintf("services:\n  demo:\n    name: Demo API\n    type: REST\n    slug: %s\n    path: nested/example\n    tags: [invoices, demo]\n    description: Test service\n    target: https://private.example\n    key: sensitive.key\n", slug))
	writePlayback(t, root, "nested/example/openapi.yaml", templateContract)
	writePlayback(t, root, "nested/example/stub-mappings.yaml", "mappings:\n  - "+singleImport+"\n")
	writePlayback(t, root, "nested/example/logo.svg", "<svg/>")
	return root
}

func TestTemplateSources(t *testing.T) {
	a, b := templateFixture(t, "z-custom"), t.TempDir()
	writePlayback(t, b, "wiremock.yaml", "services: {a: {type: Unstructured, name: Simple}}")
	items, err := readTemplates([]string{a, b})
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	if items[0].Slug != "a" || items[0].Type != "Unstructured" || items[0].Mappings == nil || len(items[0].Mappings) != 0 {
		t.Fatal(items[0])
	}
	v := items[1]
	if v.Slug != "z-custom" || v.Name != "Demo API" || v.Description != "Test service" || v.OpenAPI != templateContract || len(v.Mappings) != 1 || len(v.Tags) != 2 || v.Logo == nil || v.Logo.ContentType != "image/svg+xml" || string(v.Logo.Data) != "<svg/>" {
		t.Fatal(v)
	}
	if raw, _ := json.Marshal(items); bytes.Contains(raw, []byte("private.example")) || bytes.Contains(raw, []byte("sensitive.key")) {
		t.Fatal("sent runtime configuration")
	}
	if _, err := readTemplates([]string{a, a}); err == nil {
		t.Fatal("duplicate slug")
	}
	writePlayback(t, a, "nested/example/logo.gif", "GIF89a")
	if _, err := readTemplates([]string{a}); err == nil {
		t.Fatal("ambiguous logo")
	}
	for _, raw := range []string{"{}", "services: {}", "services: {a: {type: gRPC}}", "services: {a: {type: GraphQL}}", "services: {a: {type: REST}}", "services: {a: {type: Unstructured, path: ../parent}}"} {
		writePlayback(t, b, "wiremock.yaml", raw)
		if _, err := readTemplates([]string{b}); err == nil {
			t.Fatal(raw)
		}
	}
	writePlayback(t, b, "wiremock.yaml", "services: {a: {type: Unstructured}}")
	if err := os.Symlink(a, filepath.Join(b, "a")); err == nil {
		if _, err := readTemplates([]string{b}); err == nil {
			t.Fatal("followed symlink")
		}
	}
}

func TestTemplatesSyncConfirmation(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local")
	root := templateFixture(t, "demo-api")
	for _, tc := range []struct {
		name, answer string
		args         []string
		requests     int32
		bad          bool
	}{
		{"preview", "", []string{"--dry-run"}, 1, false},
		{"decline", "n\n", nil, 1, true},
		{"eof", "", nil, 1, true},
		{"accept", "y\n", nil, 2, false},
		{"force", "", []string{"-f"}, 2, false},
		{"keep", "", []string{"--no-prune"}, 2, false},
		{"invalid", "", []string{"--force", "--no-prune"}, 0, true},
		{"conflict", "", []string{"--prune", "--no-prune"}, 0, true},
		{"stale", "yes\n", nil, 2, true},
		{"bad-plan", "yes\n", nil, 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			revision := strings.Repeat("b", 64)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				var in models.TemplateSync
				if r.Method != "POST" || r.URL.Path != "/api/v1/api-templates/sync" || r.Header.Get("Authorization") != "Bearer local" || json.NewDecoder(r.Body).Decode(&in) != nil {
					t.Error("bad request")
				}
				if len(in.Templates) != 1 || in.DryRun != (n == 1) || in.Prune != (tc.name != "keep") || n == 2 && in.Revision != revision {
					t.Error("invalid plan or unexpected publication")
				}
				if n == 2 && tc.name == "stale" {
					http.Error(w, "secret", 412)
					return
				}
				action := "delete"
				if !in.Prune {
					action = "keep"
				}
				plan := models.TemplatePlan{Revision: revision, Actions: []models.TemplateAction{{Action: "create", Name: "Demo API", Slug: "demo-api"}, {Action: action, Name: "Remote", Slug: "remote"}}}
				if tc.name == "bad-plan" {
					plan.Actions = plan.Actions[1:]
				}
				json.NewEncoder(w).Encode(plan)
			}))
			defer server.Close()
			args := append([]string{"sync", "--api", server.URL, "--wiremock-dir", root}, tc.args...)
			var out, log bytes.Buffer
			err := templatesCommand(context.Background(), args, strings.NewReader(tc.answer), &out, &log)
			if (err != nil) != tc.bad || calls.Load() != tc.requests {
				t.Fatal(err, calls.Load(), out.String(), log.String())
			}
			if tc.name == "stale" && (!strings.Contains(err.Error(), "412") || strings.Contains(err.Error(), "secret")) {
				t.Fatal(err)
			}
			if tc.name == "accept" && !strings.Contains(log.String(), "remote") {
				t.Fatal(log.String())
			}
			if tc.name == "keep" && (!strings.Contains(out.String(), "keep") || log.Len() != 0) {
				t.Fatal(out.String(), log.String())
			}
		})
	}
}

func TestTemplatesSyncMultipleDirectories(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "demo")
	a, b := templateFixture(t, "one"), templateFixture(t, "two")
	t.Setenv("WMC_TEMPLATES_SYNC_DRY_RUN", "true")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in models.TemplateSync
		if json.NewDecoder(r.Body).Decode(&in) != nil || !in.DryRun || len(in.Templates) != 2 {
			t.Error("expected two local templates and dry-run")
		}
		json.NewEncoder(w).Encode(models.TemplatePlan{Revision: strings.Repeat("a", 64), Actions: []models.TemplateAction{{Slug: "one", Name: "Demo API", Action: "unchanged"}, {Slug: "two", Name: "Demo API", Action: "update"}}})
	}))
	defer server.Close()
	var out bytes.Buffer
	if err := runCommand([]string{"templates", "sync", "--wiremock-dir", a, "--wiremock-dir=" + b, "--api", server.URL}, &out, io.Discard); err != nil || !strings.Contains(out.String(), "1 to sync") {
		t.Fatal(out.String(), err)
	}
}

func TestTemplatesSyncBodyFiles(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local")
	root := templateFixture(t, "demo-api")
	dir := filepath.Join(root, "nested", "example")
	writePlayback(t, dir, "stub-mappings.yaml", filePlaybackBundle)
	writePlayback(t, dir, "__files/empty", "")
	writePlayback(t, dir, "__files/image.dat", "\x00\xfe\xff")
	writePlayback(t, dir, "__files/private", "unrelated")
	var calls atomic.Int32
	revision := strings.Repeat("a", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var in models.TemplateSync
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || len(in.Templates) != 1 || in.DryRun != (n == 1) || n == 2 && in.Revision != revision {
			t.Errorf("unexpected sync request %d: %v", n, err)
			w.WriteHeader(400)
			return
		}
		raw, err := json.Marshal(in.Templates[0].Mappings)
		if err != nil || bytes.Contains(raw, []byte("bodyFileName")) || bytes.Contains(raw, []byte("unrelated")) || !bytes.Contains(raw, []byte(`"body":"first {{request.method}}"`)) || !bytes.Contains(raw, []byte(`"base64Body":"AP7/"`)) || !bytes.Contains(raw, []byte(`"body":""`)) {
			t.Errorf("unexpected response files in request %d: %s", n, raw)
		}
		if n == 1 {
			if err := os.WriteFile(filepath.Join(dir, "__files", "nested", "example.txt"), []byte("changed after preview"), 0600); err != nil {
				t.Error(err)
			}
		}
		json.NewEncoder(w).Encode(models.TemplatePlan{Revision: revision, Actions: []models.TemplateAction{{Slug: "demo-api", Name: "Demo API", Action: "create"}}})
	}))
	defer server.Close()
	run := func() error {
		return runCommand([]string{"templates", "sync", "--wiremock-dir", root, "--api", server.URL, "--no-prune"}, io.Discard, io.Discard)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "__files") || calls.Load() != 0 {
		t.Fatal("missing file was ignored", err, calls.Load())
	}
	writePlayback(t, dir, "__files/nested/example.txt", "first {{request.method}}")
	if err := run(); err != nil || calls.Load() != 2 {
		t.Fatal(err, calls.Load())
	}
}
