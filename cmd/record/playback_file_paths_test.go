package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const nestedResponseFiles = `mappings:
  - request: {method: GET, urlPathPattern: "/docs/[^/]+/[^/]+"}
    response:
      status: 200
      transformers: [response-template]
      bodyFileName: "locales/{{request.pathSegments.[1]}}/page-{{request.pathSegments.[2]}}-v{{request.query.version}}.txt"
  - request: {method: GET, urlPath: /index}
    response:
      status: 200
      transformers: [response-template]
      bodyFileName: "locales/{{request.query.language}}/index.txt"
`

func TestPlaybackFileTemplateNested(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "shop/stub-mappings.yaml", nestedResponseFiles)
	writePlayback(t, dir, "shop/__files/locales/en/page-start-v1.txt", "Start {{request.method}}")
	writePlayback(t, dir, "shop/__files/locales/en/index.txt", "INDEX")
	writePlayback(t, dir, "shop/__files/locales/fr/page-start-v2.txt", "Démarrer")
	writePlayback(t, dir, "shop/__files/locales/en/page-unrelated.txt", "{{#if}}")
	writePlayback(t, dir, "shop/__files/locales/.test/index.txt", "private")
	s := &playbackService{config: filepath.Join(dir, "wiremock.yaml"), key: "shop"}
	reload := func(want bool) {
		t.Helper()
		if changed, err := s.reload(); err != nil || changed != want {
			t.Fatal(changed, err)
		}
	}
	check := func(path string, status int, want string) {
		t.Helper()
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != status || status == 200 && w.Body.String() != want || strings.Contains(w.Body.String(), "private") {
			t.Fatal(path, w.Code, w.Body)
		}
	}
	reload(true)
	check("/docs/en/start?version=1", 200, "Start GET")
	check("/docs/fr/start?version=2", 200, "Démarrer")
	check("/index?language=en", 200, "INDEX")
	for _, lang := range []string{"fr", ".test", "en%2F..%2Fen", "en%5C..%5Cen", "..", "%2Fen"} {
		check("/index?language="+lang, 500, "")
	}
	writePlayback(t, dir, "shop/__files/locales/de/notes.txt", "ignored")
	reload(false)
	writePlayback(t, dir, "shop/__files/locales/de/index.txt", "Inhalt")
	reload(true)
	check("/index?language=de", 200, "Inhalt")
	if err := os.Remove(filepath.Join(dir, "shop/__files/locales/de/index.txt")); err != nil {
		t.Fatal(err)
	}
	reload(true)
	check("/index?language=de", 500, "")
}

func TestPlaybackFileTemplateDirectoryLinks(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "shop/stub-mappings.yaml", nestedResponseFiles)
	writePlayback(t, dir, "shop/__files/locales/en/page-start-v1.txt", "public")
	writePlayback(t, dir, "shop/__files/locales/en/index.txt", "public")
	writePlayback(t, dir, "shop/__files/outside/index.txt", "private")
	s := &playbackService{config: filepath.Join(dir, "wiremock.yaml"), key: "shop"}
	if _, err := s.reload(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "shop/__files/outside"), filepath.Join(dir, "shop/__files/locales/de")); err != nil {
		t.Skip(err)
	}
	if changed, err := s.reload(); err == nil || changed {
		t.Fatal("accepted linked directory", changed, err)
	}
}

func TestPlaybackFileTemplatePathLimits(t *testing.T) {
	const slot = "{{request.method}}"
	for _, bad := range []string{"../" + slot, "/" + slot, slot + "/../data", slot + "//file", "C:/" + slot, "dir\\" + slot, slot + "\x00", strings.Repeat("a/", 32) + slot, strings.Repeat("a", 4096) + slot} {
		if _, err := responsePattern(bad); err == nil {
			t.Errorf("accepted invalid path of length %d", len(bad))
		}
	}
	pattern, err := responsePattern("v[1]." + slot + "+{{request.query.id}}.txt")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"v[1].GET+42.txt", "v1.GET+42.txt", "v[1].GET42.txt", "v[1]xGET+42.txt"} {
		writePlayback(t, dir, "__files/"+name, "body")
	}
	if names, err := pattern.list(dir); err != nil || len(names) != 1 || names[0] != "v[1].GET+42.txt" {
		t.Fatal(names, err)
	}
}
