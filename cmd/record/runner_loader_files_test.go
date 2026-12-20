package main

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/runnerext"
)

func TestRunnerExtensionsLoaderFiles(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const binary = "\x00\xff{{#if}}"
	for _, name := range []string{"shop", "other"} {
		if name == "other" {
			writePlayback(t, dir, name+"/stub-mappings.yaml", "mappings: []")
		}
		writePlayback(t, dir, name+"/__files/loader/greet.txt", name+" {{request.query.name}}")
		writePlayback(t, dir, name+"/__files/loader/data.bin", binary)
	}
	_, urls := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$FileLoader", "fixture.Fixture$FileIdentity"}, "--use-chunked-encoding", "body_file")
	base, other := urls["Serving shop"], urls["Serving other"]
	reload := urls["Serving Runner admin"] + "/v1/serve/reload"
	check := func(service, want string) {
		t.Helper()
		if got := playbackRequest(t, "GET", service+"/loaded-text?name=Jo", "", 200); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
	check(base, "shop Jo")
	check(other, "other Jo")
	req, err := http.NewRequest("GET", base+"/loaded-bytes", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "identity")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || res.Header.Get("X-File-Name") != "loader/data.bin" || string(b) != binary || len(res.TransferEncoding) != 1 || res.TransferEncoding[0] != "chunked" {
		t.Fatal(res.Status, res.Header, b, res.TransferEncoding, err)
	}
	const message = "shop/__files/loader/greet.txt"
	writePlayback(t, dir, "shop/__files/ignored.txt", "untouched")
	if got := playbackRequest(t, "POST", reload, "", 200); strings.Contains(got, "reloaded") {
		t.Fatal(got)
	}
	writePlayback(t, dir, message, "changed {{request.query.name}}")
	playbackRequest(t, "POST", reload, "", 200)
	check(base, "changed Jo")
	check(other, "other Jo")
	writePlayback(t, dir, message, "{{#if}}")
	playbackRequest(t, "POST", reload, "", 500)
	check(base, "changed Jo")
	if err := os.Remove(filepath.Join(dir, message)); err != nil {
		t.Fatal(err)
	}
	playbackRequest(t, "POST", reload, "", 500)
	check(base, "changed Jo")
	writePlayback(t, dir, message, "restored {{request.query.name}}")
	playbackRequest(t, "POST", reload, "", 200)
	check(base, "restored Jo")
	const yaml = "shop/stub-mappings.yaml"
	writePlayback(t, dir, yaml, "mappings: [{request: {method: GET, url: /local}, response: {body: local}}]")
	playbackRequest(t, "POST", reload, "", 200)
	if err := os.Remove(filepath.Join(dir, yaml)); err != nil {
		t.Fatal(err)
	}
	playbackRequest(t, "POST", reload, "", 500)
	if got := playbackRequest(t, "GET", base+"/local", "", 200); got != "local" {
		t.Fatal(got)
	}
	check(base, "restored Jo")
}

func TestLoaderFilesShareYAMLLimits(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "__files/example.txt", "ok")
	writePlayback(t, dir, "__files/bytes.bin", "\x00\xff")
	for _, tc := range []struct {
		name          string
		size, entries int
		templated     bool
	}{
		{"../file", 0, 0, false}, {":0/page", 0, 0, false}, {"missing", 0, 0, false},
		{"example.txt", bundleLimit - 1, 0, false}, {"example.txt", 0, 4096, false},
		{"bytes.bin", 0, 0, true}, {"{{request.query.path}}", 0, 0, false},
	} {
		catalog := playbackFileCatalog{java: true, size: tc.size, entries: tc.entries}
		resolve := catalog.loaderFiles(dir, bodyFileHashes{}, 0)
		if _, err := resolve([]runnerext.FileRequest{{Name: tc.name, Templated: tc.templated}}); err == nil {
			t.Errorf("accepted %+v", tc)
		}
	}
	hashes := bodyFileHashes{}
	resolve := (playbackFileCatalog{java: true}).loaderFiles(dir, hashes, 0)
	got, err := resolve([]runnerext.FileRequest{{Name: "bytes.bin", Templated: true, Literal: true}})
	if err != nil || len(got) != 1 || string(got[0]["bytes.bin"]) != "\x00\xff" || len(hashes) != 1 {
		t.Fatal(got, err)
	}
	writePlayback(t, dir, "__files/bytes.bin", "different")
	resolve = (playbackFileCatalog{java: true}).loaderFiles(dir, hashes, 0)
	if _, err := resolve([]runnerext.FileRequest{{Name: "bytes.bin"}}); err == nil {
		t.Fatal("accepted inconsistent contents")
	}
}

func TestRunnerExtensionsLoaderFileTemplates(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const binary = "\x00\xff{{request.method}}"
	for _, name := range []string{"shop", "other"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", `mappings:
  - request: {method: GET, urlPath: /secret}
    response: {status: 200, bodyFileName: "docs/internal/private/index.txt"}
`)
		writePlayback(t, dir, name+"/__files/docs/en/index.txt", name+" {{request.query.name}}")
		writePlayback(t, dir, name+"/__files/docs/internal/private/index.txt", "private-value")
		writePlayback(t, dir, name+"/__files/media/box.bin", binary)
	}
	_, urls := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$FileTemplateLoader"}, "--use-chunked-encoding", "body_file")
	base := urls["Serving shop"]
	reload := urls["Serving Runner admin"] + "/v1/serve/reload"
	check := func(lang, want string) {
		t.Helper()
		req, err := http.NewRequest("GET", base+"/loaded-page?lang="+lang+"&name=Lee", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", "identity")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 || string(data) != want || res.Header.Get("X-Lang") != lang || strings.Join(res.TransferEncoding, ",") != "chunked" {
			t.Fatalf("%s %s %s %v %v", lang, res.Status, data, res.Header, err)
		}
	}
	check("en", "shop Lee")
	if got := playbackRequest(t, "GET", base+"/filtered", "", 200); got != binary {
		t.Fatalf("binary %q", got)
	}
	if got := playbackRequest(t, "GET", base+"/secret", "", 200); got != "private-value" {
		t.Fatal(got)
	}
	for _, lang := range []string{"missing", "internal%2Fprivate", "..%2Fdocs%2Fen"} {
		res, err := http.Get(base + "/loaded-page?lang=" + lang)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode < 400 || strings.Contains(string(body), "private-value") {
			t.Fatalf("unlisted path %s: %d %s", lang, res.StatusCode, body)
		}
	}
	const added = "shop/__files/docs/fr/index.txt"
	writePlayback(t, dir, added, "bonjour {{request.query.name}}")
	playbackRequest(t, "POST", reload, "", 200)
	check("fr", "bonjour Lee")
	check("en", "shop Lee")
	writePlayback(t, dir, added, "{{#if}}")
	playbackRequest(t, "POST", reload, "", 500)
	check("fr", "bonjour Lee")
	if err := os.Remove(filepath.Join(dir, added)); err != nil {
		t.Fatal(err)
	}
	playbackRequest(t, "POST", reload, "", 200)
	check("en", "shop Lee")
	res, err := http.Get(base + "/loaded-page?lang=fr")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode < 400 {
		t.Fatal("removed file still available", res.Status)
	}
}

func TestLoaderTemplateFilesStayWithinSelection(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "__files/stock/en.txt", "selected")
	writePlayback(t, dir, "__files/stock/sub/en.txt", "not selected")
	writePlayback(t, dir, "__files/stock/.hidden.txt", "not selected")
	catalog := playbackFileCatalog{java: true, watches: make(fileWatches)}
	hashes := bodyFileHashes{}
	resolve := catalog.loaderFiles(dir, hashes, 0)
	sets, err := resolve([]runnerext.FileRequest{{Name: "stock/{{request.query.key}}.txt", Templated: true}})
	if err != nil || len(sets) != 1 || len(sets[0]) != 1 || string(sets[0]["stock/en.txt"]) != "selected" || len(hashes) != 1 {
		t.Fatal(sets, hashes, err)
	}
	if len(catalog.watches) != 1 || !catalog.watches.unchanged(dir) {
		t.Fatal("missing file watch")
	}
	writePlayback(t, dir, "__files/stock/fr.txt", "new")
	if catalog.watches.unchanged(dir) {
		t.Fatal("new candidate did not trigger a reload")
	}
	for _, invalid := range []string{"../{{request.method}}", "stock/../{{request.query.key}}", "stock/{{request.query.key}}.absent"} {
		if _, err := catalog.loaderFiles(dir, bodyFileHashes{}, 0)([]runnerext.FileRequest{{Name: invalid, Templated: true}}); err == nil {
			t.Error("accepted", invalid)
		}
	}
}

func TestRunnerExtensionsLoaderWatchWithoutBundle(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	for _, name := range []string{"shop", "other"} {
		writePlayback(t, dir, name+"/__files/docs/en/index.txt", name)
		writePlayback(t, dir, name+"/__files/media/box.bin", "static")
	}
	_, urls := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$FileTemplateLoader"}, "--watch")
	url := urls["Serving shop"] + "/loaded-page?lang=en"
	if got := playbackRequest(t, "GET", url, "", 200); got != "shop" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/__files/docs/en/index.txt", "updated")
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		if playbackRequest(t, "GET", url, "", 200) == "updated" {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatal("watch missed a loader file change without a YAML bundle")
}

func TestRunnerExtensionsMissingBundleRequiresMappings(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	// A valid request filter alone must not hide an accidentally missing bundle.
	jar := buildExtensionFixture(t, dir, nil, false)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	err := runPlaybackMode(ctx, []string{"--wiremock-jar", jar, "--wiremock-dir", dir}, io.Discard, io.Discard, true)
	if err == nil || !strings.Contains(err.Error(), "stub-mappings.yaml") || !strings.Contains(err.Error(), "MappingsLoaderExtension") {
		t.Fatal(err)
	}
}
