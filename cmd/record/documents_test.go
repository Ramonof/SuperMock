package main

import (
	"bytes"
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
)

func TestDocumentPushPullPreserveSettingsAndBytes(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	for _, tc := range []struct{ kind, path, media, document, view, settings, query string }{
		{"open-api", "openapi-contract", "application/yaml", "openapi: 3.0.0\n# keep комментарий\n", "editor", `{"enabled":true,"revision":"37","mode":"soft","validateResponses":true,"generateStubs":true}`, "mode=soft&revision=37&scope=requests-and-responses"},
		{"open-api", "openapi-contract", "application/yaml", "openapi: 3.0.3\n", "editor", `{"enabled":true,"revision":"38","mode":"none","validateResponses":false}`, "mode=none&revision=38"},
		{"open-api", "openapi-contract", "application/yaml", "openapi: 3.0.1\n", "editor", `{"enabled":false,"revision":"0","mode":"off","validateResponses":false}`, "revision=0"},
		{"graphql", "graphql-schema", "application/graphql", "type Query { ping: Int }\n", "configuration", `{"federated":true,"revision":"7"}`, "federation=true&revision=7"},
		{"graphql", "graphql-schema", "application/graphql", "type Query { ping: String }\n", "configuration", "", "revision=0"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer private-token" || r.URL.Path != "/api/v1/projects/7/"+tc.path {
					t.Error(r.URL)
				}
				if r.Method == "GET" {
					if r.URL.RawQuery == "" {
						fmt.Fprint(w, tc.document)
						return
					}
					if r.URL.RawQuery != "view="+tc.view {
						t.Error("unexpected settings URL", r.URL)
					}
					if tc.settings == "" {
						w.WriteHeader(204)
						return
					}
					fmt.Fprint(w, tc.settings)
					return
				}
				body, err := io.ReadAll(r.Body)
				if err != nil || string(body) != tc.document || r.Method != "PUT" || r.URL.RawQuery != tc.query || r.Header.Get("Content-Type") != tc.media {
					t.Error(string(body), r.URL, err)
				}
				writes.Add(1)
				w.WriteHeader(204)
			}))
			defer server.Close()
			var out bytes.Buffer
			cfg := []string{tc.kind, "pull", "7", "--api", server.URL}
			if err := runCommand(cfg, &out, io.Discard); err != nil || out.String() != tc.document {
				t.Fatal(err, out.String())
			}
			path := filepath.Join(t.TempDir(), "sub", "doc")
			if err := runCommand(append(cfg, "--file", path), io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			if err := runCommand(append(cfg, "-f", path), io.Discard, io.Discard); err == nil {
				t.Fatal("local file overwritten without --overwrite")
			}
			if err := runCommand(append(cfg, "--overwrite", "-f", path), io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			cfg[1] = "push"
			if err := runCommand(append(cfg, "-f", path), io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			if err := documentCommand(context.Background(), cfg, strings.NewReader(tc.document), io.Discard, io.Discard); err != nil || writes.Load() != 2 {
				t.Fatal(err, writes.Load())
			}
		})
	}
}

func TestDocumentErrorsPreserveLocalAndRemote(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "private-token")
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			writes.Add(1)
			http.Error(w, "private-token", 409)
			return
		}
		switch {
		case r.URL.RawQuery == "":
			w.WriteHeader(204)
		case strings.Contains(r.URL.Path, "/7/"):
			fmt.Fprint(w, `{"enabled":true,"revision":"9","mode":"hard","validateResponses":false}`)
		default:
			fmt.Fprint(w, "{}")
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "existing")
	if err := os.WriteFile(path, []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runCommand([]string{"graphql", "pull", "7", "--api", server.URL, "--overwrite", "-f", path}, io.Discard, io.Discard); err == nil {
		t.Fatal("missing document accepted")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "local" {
		t.Fatal(string(data), err)
	}
	for _, tc := range []struct{ kind, id, body string }{
		{"open-api", "0", "doc"}, {"open-api", "8", "doc"}, {"graphql", "8", "doc"}, {"graphql", "7", "   "}, {"open-api", "7", strings.Repeat("x", documentLimit+1)},
		{"open-api", "7", "doc"},
	} {
		args := []string{tc.kind, "push", "--api", server.URL, tc.id}
		err := documentCommand(context.Background(), args, strings.NewReader(tc.body), io.Discard, io.Discard)
		if err == nil || strings.Contains(err.Error(), "private-token") {
			t.Fatal(tc.id, err)
		}
	}
	if writes.Load() != 1 {
		t.Fatal(writes.Load())
	}
}
