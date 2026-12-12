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

func TestRedirectJourneyStaysInRecorder(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Supermock-Recorder-Hop") == "" {
			t.Error("client bypassed recorder")
		}
		link := "http://" + r.Host + "/v1/item"
		switch r.URL.Path {
		case "/v1/start":
			w.Header().Set("Location", link)
			w.WriteHeader(http.StatusTemporaryRedirect)
		case "/v1/item":
			w.Header().Set("Content-Type", "application/json")
			w.Header().Add("Link", "<"+link+">")
			w.Header().Add("Link", "<https://other.example/item>")
			fmt.Fprintf(w, `{"self":%q}`, link)
		default:
			http.NotFound(w, r)
		}
	}))
	defer up.Close()
	dir := t.TempDir()
	address, _ := startTestRecorder(t, []string{"-port", "0", "-target", up.URL + "/v1", "-out", dir})
	res, err := http.Get(address + "/start")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.Request.URL.String() != address+"/item" || string(body) != fmt.Sprintf(`{"self":%q}`, address+"/item") ||
		strings.Join(res.Header.Values("Link"), ",") != "<"+address+"/item>,<https://other.example/item>" {
		t.Fatal(res.Request.URL, res.Header, string(body), err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil || !strings.Contains(string(data), up.URL+"/v1/item") || strings.Contains(string(data), address) {
			t.Fatal(path, string(data), err)
		}
	}
	disabled, _ := startTestRecorder(t, []string{"-port", "0", "-no-rewrite-origin-hostname", "-target", up.URL + "/v1", "-out", dir})
	res, err = http.Get(disabled + "/item")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err = io.ReadAll(res.Body)
	if err != nil || string(body) != fmt.Sprintf(`{"self":%q}`, up.URL+"/v1/item") {
		t.Fatal(string(body), err)
	}
}

func TestManifestHostnameRewriteOverrides(t *testing.T) {
	for _, global := range []string{"", "global: {rewriteOriginHostname: false}\n", "global: {rewriteOriginHostname: true}\n"} {
		config := writeManifest(t, global+`services:
  a: {target: 'https://catalog', out: a}
  b: {target: 'https://catalog', out: b, rewriteOriginHostname: false}
  c: {target: 'https://catalog', out: c, rewriteOriginHostname: true}
`)
		services, err := parseServices([]string{"many", "-config", config}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range services {
			wantDisabled := s.name == "b" || s.name == "a" && strings.Contains(global, "false")
			if s.target.NoRewriteOriginHostname != wantDisabled {
				t.Fatal(global, s.name, s.target.NoRewriteOriginHostname)
			}
		}
	}
}
