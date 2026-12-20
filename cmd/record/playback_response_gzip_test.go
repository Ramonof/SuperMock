package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPlaybackResponseGzip(t *testing.T)         { checkResponseGzip(t, false) }
func TestRunnerExtensionsResponseGzip(t *testing.T) { checkResponseGzip(t, true) }

func checkResponseGzip(t *testing.T, java bool) {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/__files/large.txt", strings.Repeat("вода", 8192))
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: ANY, urlPath: /item}
    response:
      status: 200
      headers: {Content-Type: text/plain, ETag: '"v1"', Vary: Origin}
      body: 'value={{request.query.q}}'
      transformers: [response-template]
  - request: {method: GET, urlPath: /file}
    response: {status: 200, bodyFileName: large.txt}
  - request: {method: GET, urlPath: /slow}
    response: {status: 200, body: abcdef, chunkedDribbleDelay: {numberOfChunks: 3, totalDuration: 60}}
  - request: {method: GET, urlPath: /encoded}
    response: {status: 200, body: opaque, headers: {Content-Encoding: br}}
  - request: {method: GET, urlPath: /empty}
    response: {status: 204}
  - request:
      method: GET
      urlPath: /cached
      headers:
        If-None-Match: {equalTo: 'W/"v1"'}
        If-Match: {equalTo: '"v2"'}
        If-Range: {equalTo: '"v1--gzip"'}
    response: {status: 304, headers: {ETag: 'W/"v1"'}}
`)
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir)
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 2, "--wiremock-dir", dir)["shop"]
	}
	cached, err := http.NewRequest("GET", base+"/cached", nil)
	if err != nil {
		t.Fatal(err)
	}
	cached.Header.Set("Accept-Encoding", "gzip")
	cached.Header.Set("If-None-Match", `W/"v1--gzip"`)
	cached.Header.Set("If-Match", `"v2--gzip"`)
	cached.Header.Set("If-Range", `"v1--gzip"`)
	result, err := http.DefaultClient.Do(cached)
	if err != nil {
		t.Fatal(err)
	}
	result.Body.Close()
	if result.StatusCode != 304 || result.Header.Get("ETag") != `W/"v1--gzip"` || result.Header.Get("Content-Encoding") != "" {
		t.Fatal(result.StatusCode, result.Header)
	}
	for _, tc := range []struct{ method, path, accept, encoding, want string }{
		{"GET", "/item?q=42", "gzip", "gzip", "value=42"},
		{"POST", "/item?q=x", "br, GZip; q=0.5", "gzip", "value=x"},
		{"GET", "/item?q=off", "gzip;q=0", "", "value=off"},
		{"HEAD", "/item?q=head", "gzip", "", ""},
		{"GET", "/file", "gzip", "gzip", strings.Repeat("вода", 8192)},
		{"GET", "/slow", "gzip", "gzip", "abcdef"},
		{"GET", "/encoded", "gzip", "br", "opaque"},
		{"GET", "/empty", "gzip", "", ""},
	} {
		req, err := http.NewRequest(tc.method, base+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept-Encoding", tc.accept)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer resp.Body.Close()
			if got := resp.Header.Get("Content-Encoding"); got != tc.encoding {
				t.Errorf("%s %s: encoding %q, want %q (status %d)", tc.method, tc.path, got, tc.encoding, resp.StatusCode)
				return
			}
			var body io.Reader = resp.Body
			if tc.encoding == "gzip" {
				z, err := gzip.NewReader(resp.Body)
				if err != nil {
					t.Fatal(tc.path, err)
				}
				defer z.Close()
				body = z
				if strings.HasPrefix(tc.path, "/item") && (resp.Header.Get("ETag") != `"v1--gzip"` || !strings.Contains(strings.Join(resp.Header.Values("Vary"), ","), "Origin")) {
					t.Error(resp.Header)
				}
			}
			data, err := io.ReadAll(body)
			if err != nil || string(data) != tc.want {
				t.Errorf("%s: status=%d body=%d bytes, err=%v", tc.path, resp.StatusCode, len(data), err)
			}
		}()
	}
}

func TestPlaybackDisableGzip(t *testing.T)         { checkDisableGzip(t, false) }
func TestRunnerExtensionsDisableGzip(t *testing.T) { checkDisableGzip(t, true) }
func checkDisableGzip(t *testing.T, java bool) {
	t.Helper()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: [{request: {method: GET, url: /}, response: {status: 200, body: hello}}]")
	var base string
	if java {
		_, routes := startExtensionFixture(t, dir, "--disable-gzip")
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 2, "--wiremock-dir", dir, "--disable-gzip")["shop"]
	}
	req, err := http.NewRequest("GET", base+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || string(data) != "hello" || resp.Header.Get("Content-Encoding") != "" {
		t.Fatal(resp.Header, string(data), err)
	}
}
