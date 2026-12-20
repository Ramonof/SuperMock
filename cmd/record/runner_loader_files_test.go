package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"SuperStub/internal/runnerext"
)

func TestRunnerExtensionsLoaderFiles(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const binary = "\x00\xff{{#if}}"
	for _, name := range []string{"shop", "other"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", "mappings: []")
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
