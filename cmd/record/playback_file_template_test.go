package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fileTemplateBundle = `mappings:
  - request: {method: GET, urlPathPattern: "/page/[^/]+"}
    response:
      status: 200
      transformers: [response-template]
      bodyFileName: "pages/{{request.pathSegments.[1]}}.txt"
      headers: {X-Page: "{{request.pathSegments.[1]}}"}
  - request: {method: GET, urlPath: /raw}
    response:
      status: 200
      transformers: [response-template]
      transformerParameters: {disableBodyFileTemplating: true}
      bodyFileName: "pages/{{request.query.id}}.txt"
      headers: {X-Page: "{{request.method}}"}
  - request: {method: GET, urlPath: /asset}
    response:
      status: 200
      transformers: [response-template]
      transformerParameters: {disableBodyFileTemplating: true}
      bodyFileName: "logo.bin"
      headers: {X-Page: "{{request.method}}"}
`

func setupFileTemplates(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", fileTemplateBundle)
	writePlayback(t, dir, "shop/__files/pages/en.txt", "Hello {{request.query.name}}")
	writePlayback(t, dir, "shop/__files/pages/fr.txt", "Bonjour {{request.query.name}}")
	writePlayback(t, dir, "shop/__files/pages/nested/no.txt", "private")
	writePlayback(t, dir, "shop/__files/private.txt", "private")
	writePlayback(t, dir, "shop/__files/pages/.hidden.txt", "private")
	writePlayback(t, dir, "shop/__files/logo.bin", "\x00\xff{{bad}}")
	return dir
}

func TestPlaybackFileTemplates(t *testing.T) {
	dir := setupFileTemplates(t)
	urls := startPlayback(t, 2, "--wiremock-dir", dir, "--admin-port=-1", "--use-chunked-encoding", "body_file")
	checkFileTemplates(t, dir, urls["shop"], urls["Runner admin"])
}

func checkFileTemplates(t *testing.T, dir, base, admin string) {
	t.Helper()
	check := func(path, header, want string) {
		t.Helper()
		req, err := http.NewRequest("GET", base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", "identity")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 || string(data) != want || res.Header.Get("X-Page") != header || strings.Join(res.TransferEncoding, ",") != "chunked" {
			t.Fatal(path, res.Status, res.Header, res.TransferEncoding, string(data), err)
		}
	}
	check("/page/en?name=Sam", "en", "Hello Sam")
	check("/page/fr?name=Li", "fr", "Bonjour Li")
	check("/raw?id=en", "GET", "Hello {{request.query.name}}")
	check("/asset", "GET", "\x00\xff{{bad}}")
	for _, name := range []string{"missing", ".hidden", "../private", "nested/no", "nested\\no", "/private", "..%2fprivate"} {
		res, err := http.Get(base + "/raw?id=" + url.QueryEscape(name))
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode < 400 || strings.Contains(string(data), "private") {
			t.Fatal(name, res.Status, string(data), err)
		}
	}
	writePlayback(t, dir, "shop/__files/pages/es.txt", "Hola {{request.query.name}}")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	check("/page/es?name=Luz", "es", "Hola Luz")
	writePlayback(t, dir, "shop/__files/pages/en.txt", "Updated {{request.query.name}}")
	check("/page/en?name=Ann", "en", "Hello Ann")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	check("/page/en?name=Ann", "en", "Updated Ann")
}

func TestPlaybackFileTemplateReloadSafety(t *testing.T) {
	dir := setupFileTemplates(t)
	service := &playbackService{config: filepath.Join(dir, "wiremock.yaml"), key: "shop"}
	reload := func(changed, success bool) {
		t.Helper()
		got, err := service.reload()
		if got != changed || (err == nil) != success {
			t.Fatal(got, err)
		}
	}
	reload(true, true)
	writePlayback(t, dir, "shop/__files/pages/notes.md", "ignored")
	reload(false, true)
	writePlayback(t, dir, "shop/__files/pages/en.txt", "{{#if}}")
	reload(false, false)
	w := httptest.NewRecorder()
	service.ServeHTTP(w, httptest.NewRequest("GET", "/page/en?name=Sam", nil))
	if w.Code != 200 || w.Body.String() != "Hello Sam" {
		t.Fatal(w.Code, w.Body)
	}
	if err := os.Remove(filepath.Join(dir, "shop/__files/pages/en.txt")); err != nil {
		t.Fatal(err)
	}
	reload(true, true)
	w = httptest.NewRecorder()
	service.ServeHTTP(w, httptest.NewRequest("GET", "/page/en", nil))
	if w.Code != 500 {
		t.Fatal(w.Code, w.Body)
	}
	for _, bad := range []string{
		strings.Replace(fileTemplateBundle, "pages/{{request.pathSegments.[1]}}.txt", "../{{request.method}}.txt", 1),
		strings.Replace(fileTemplateBundle, "pages/{{request.pathSegments.[1]}}.txt", "pages/../{{request.method}}/fr.txt", 1),
		strings.Replace(fileTemplateBundle, "disableBodyFileTemplating: true", "disableBodyFileTemplating: null", 1),
		strings.Replace(fileTemplateBundle, "transformers: [response-template]", "transformers: []", 1),
		strings.Replace(fileTemplateBundle, "pages/{{request.pathSegments.[1]}}.txt", "pages/{{bad}}.txt", 1),
	} {
		writePlayback(t, dir, "shop/stub-mappings.yaml", bad)
		reload(false, false)
	}
}

func TestPlaybackFileTemplateValidation(t *testing.T) {
	dir := setupFileTemplates(t)
	service := &playbackService{config: filepath.Join(dir, "wiremock.yaml"), key: "shop"}
	writePlayback(t, dir, "shop/__files/pages/binary.txt", "\xff")
	if _, err := service.reload(); err == nil || !strings.Contains(err.Error(), "disableBodyFileTemplating") {
		t.Fatal(err)
	}
	writePlayback(t, dir, "shop/__files/pages/binary.txt", "plain")
	if _, err := service.reload(); err != nil {
		t.Fatal(err)
	}
	if _, err := readPublishedBundle(filepath.Join(dir, "shop"), false); err == nil {
		t.Fatal("published a local file selector")
	}
	if err := os.Symlink(filepath.Join(dir, "shop/__files/private.txt"), filepath.Join(dir, "shop/__files/pages/link.txt")); err != nil {
		t.Skip("symlinks unavailable", err)
	}
	if _, err := service.reload(); err == nil {
		t.Fatal("loaded linked file")
	}
}
