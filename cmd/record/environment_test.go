package main

import (
	"bytes"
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

func TestEnvironmentCreateAndRecord(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "local-management-token")
	var calls atomic.Int32
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer local-management-token" || r.Header.Get("Content-Type") != "application/json" || r.Method != "POST" {
			t.Error("invalid admin request")
		}
		switch r.URL.Path {
		case "/base/api/v1/environments":
			var req models.EnvironmentRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Profile != "staging" || len(req.Services) != 2 || req.Services["orders"] != "Order API" || req.Services["billing"] != "billing" {
				t.Error(req, err)
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"services":{"orders":{"cloud_id":10},"billing":{"cloud_id":11}}}`)
		case "/base/api/v1/projects/10/wiremock":
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Contains(body, []byte("staging sample")) {
				t.Error(string(body), err)
			}
		default:
			t.Error("unexpected management URL", r.URL.Path)
		}
	}))
	defer admin.Close()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("management token reached upstream")
		}
		fmt.Fprint(w, "staging sample")
	}))
	defer upstream.Close()
	body := fmt.Sprintf("api: %s/base/\nservices:\n  orders: {type: REST, name: Order API, target: '%s', project: 7}\n  billing: {type: gRPC, path: bill, target: 'https://grpc.example', out: bills}\n", admin.URL, upstream.URL)
	config := writeManifest(t, body)
	args := []string{"environments", "create", "--config", config, "--profile", "staging"}
	var out bytes.Buffer
	if err := runCommand(args, &out, io.Discard); err != nil || !strings.Contains(out.String(), "record-staging.yaml") {
		t.Fatal(err, out.String())
	}
	path := profilePath(config, "staging")
	data, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(data), "local-management-token") || strings.Contains(string(data), "target") || !strings.Contains(string(data), "cloud_id: 10") {
		t.Fatal(err, string(data))
	}
	if original, err := os.ReadFile(config); err != nil || string(original) != body {
		t.Fatal("base configuration changed")
	}
	if err := runCommand(args, io.Discard, io.Discard); err == nil || calls.Load() != 1 {
		t.Fatal("existing profile not protected", err)
	}
	got, err := parseServices([]string{"many", "--config", config, "--profile", "staging"}, io.Discard)
	if err != nil || len(got) != 2 || got[0].project != 11 || got[1].project != 10 {
		t.Fatal(got, err)
	}
	h, _, err := got[1].handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/orders", nil))
	if w.Code != 200 || calls.Load() != 2 {
		t.Fatal(w.Code, w.Body.String(), calls.Load())
	}
}

func TestEnvironmentCreateRejectsInvalidResponse(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-only-token")
	for _, tc := range []struct {
		status int
		body   string
	}{
		{409, "conflict"}, {403, "test-only-token"}, {307, "redirect"}, {201, "bad JSON"},
		{201, `{"services":{"x":{"cloud_id":1}}}`},
		{201, `{"services":{"x":{"cloud_id":1},"y":{"cloud_id":1}}}`},
		{201, `{"services":{"x":{"cloud_id":1},"z":{"cloud_id":2}}}`},
		{201, `{"services":{"x":{"cloud_id":1},"y":{"cloud_id":-1}}}`},
	} {
		var requests atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests.Add(1)
			w.Header().Set("Location", "/other")
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		config := writeManifest(t, "api: "+server.URL+"\nservices: {x: {}, y: {}}")
		err := runCommand([]string{"environments", "create", "--config", config, "--profile", "dev"}, io.Discard, io.Discard)
		server.Close()
		if err == nil || strings.Contains(err.Error(), "test-only-token") || requests.Load() != 1 {
			t.Fatal(err, requests.Load())
		}
		files, err := os.ReadDir(filepath.Dir(config))
		if err != nil || len(files) != 1 {
			t.Fatal(files, err)
		}
	}
}

func TestEnvironmentPreservesConcurrentFile(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test-only-token")
	cfg := writeManifest(t, "")
	path := profilePath(cfg, "dev")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
			t.Error(err)
		}
		w.WriteHeader(201)
		fmt.Fprint(w, `{"services":{"orders":{"cloud_id":42}}}`)
	}))
	defer server.Close()
	if err := os.WriteFile(cfg, []byte("api: "+server.URL+"\nservices: {orders: {}}"), 0600); err != nil {
		t.Fatal(err)
	}
	var recovery bytes.Buffer
	err := runCommand([]string{"environments", "create", "--config", cfg, "--profile", "dev"}, io.Discard, &recovery)
	if err == nil || !strings.Contains(recovery.String(), "cloud_id: 42") || strings.Contains(recovery.String(), "test-only-token") {
		t.Fatal(err, recovery.String())
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "keep" {
		t.Fatal(err, string(got))
	}
}

func TestEnvironmentPreflight(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "")
	for _, tc := range []struct{ profile, services, want string }{
		{"../other", "{x: {}}", "profile"},
		{"test", "{x: {type: invalid}}", "unknown type"},
		{"test", "{x: {name: same}, y: {name: same}}", "duplicate"},
		{"test", "{x: {}}", "SUPERMOCK_TOKEN"},
	} {
		config := writeManifest(t, "services: "+tc.services)
		err := runCommand([]string{"environments", "create", "--config", config, "--profile", tc.profile}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(err, tc.want)
		}
	}
}
