package main

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestRunnerExtensionsStaticFiles(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	// The static path would collide with the old internal name for mapping zero.
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: GET, urlPath: /dynamic}
    response: {status: 200, bodyFileName: "pages/{{request.query.id}}.txt", transformers: [response-template]}
  - request: {method: GET, urlPath: /static}
    response: {status: 200, bodyFileName: "0/pages/en.txt", transformers: [fixture-file]}
  - request: {method: GET, urlPath: /binary}
    response: {status: 200, bodyFileName: "media/logo.bin", transformers: [fixture-file]}
  - request: {method: GET, urlPath: /plain}
    response: {status: 200, bodyFileName: "0/pages/en.txt"}
  - request: {method: GET, urlPath: /template}
    response: {status: 200, bodyFileName: "template.txt", transformers: [response-template]}
`)
	const binary = "\x00\xff{{#if}}"
	writePlayback(t, dir, "shop/__files/0/pages/en.txt", "plain {{#if}}")
	writePlayback(t, dir, "shop/__files/pages/en.txt", "dynamic {{request.method}}")
	writePlayback(t, dir, "shop/__files/media/logo.bin", binary)
	writePlayback(t, dir, "shop/__files/template.txt", "first {{request.method}}")
	_, urls := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$FileIdentity"}, "--use-chunked-encoding", "body_file")
	base, admin := urls["Serving shop"], urls["Serving Runner admin"]
	check := func(path, name, want string) {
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
		b, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != 200 || res.Header.Get("X-File-Name") != name || string(b) != want || len(res.TransferEncoding) != 1 || res.TransferEncoding[0] != "chunked" {
			t.Errorf("%s: %s %q %q %v %v", path, res.Status, res.Header.Get("X-File-Name"), b, res.TransferEncoding, err)
		}
	}
	check("/static", "0/pages/en.txt", "plain {{#if}}")
	check("/binary", "media/logo.bin", binary)
	check("/plain", "", "plain {{#if}}")
	check("/dynamic?id=en", "", "dynamic GET")
	check("/template", "", "first GET")
	writePlayback(t, dir, "shop/__files/0/pages/en.txt", "updated")
	writePlayback(t, dir, "shop/__files/template.txt", "{{#if}}")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
	check("/static", "0/pages/en.txt", "plain {{#if}}")
	check("/template", "", "first GET")
	writePlayback(t, dir, "shop/__files/template.txt", "second {{request.method}}")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	check("/static", "0/pages/en.txt", "updated")
	check("/template", "", "second GET")
	check("/dynamic?id=en", "", "dynamic GET")
}

func TestJavaStaticFilesSnapshot(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "__files/0/data.bin", "\x00\xff")
	writePlayback(t, dir, "__files/other.txt", "unreferenced")
	const source = `{"mappings":[{"request":{},"response":{"bodyFileName":"0/data.bin"}}]}`
	var indexes []int
	catalog := playbackFileCatalog{java: true}
	data, hashes, err := expandBodyFiles(dir, []byte(source), &indexes, &catalog)
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Mappings []struct{ Response rawObject }
	}
	if err := json.Unmarshal(data, &bundle); err != nil || len(bundle.Mappings) != 1 {
		t.Fatal(err, string(data))
	}
	response := bundle.Mappings[0].Response
	if len(response) != 1 || string(response["bodyFileName"]) != `"0/data.bin"` || len(hashes) != 1 || len(indexes) != 1 || indexes[0] != 0 {
		t.Fatal(string(data), hashes, indexes)
	}
	files := catalog.templates[0].Files
	if len(files) != 1 || string(files["0/data.bin"]) != "\x00\xff" {
		t.Fatal(files)
	}
	writePlayback(t, dir, "__files/0/data.bin", "changed")
	if hashes.unchanged(dir) || string(files["0/data.bin"]) != "\x00\xff" {
		t.Fatal("snapshot mutated after disk change")
	}
	for _, path := range []string{":0/data.bin", "../data.bin", "0/../other.txt", "/other.txt"} {
		if _, _, err := expandBodyFiles(dir, []byte(`{"mappings":[{"request":{},"response":{"bodyFileName":"`+path+`"}}]}`), nil, &playbackFileCatalog{java: true}); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}
