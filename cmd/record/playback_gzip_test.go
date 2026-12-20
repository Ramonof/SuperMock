package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlaybackGzip(t *testing.T)         { checkPlaybackGzip(t, false) }
func TestRunnerExtensionsGzip(t *testing.T) { checkPlaybackGzip(t, true) }

func checkPlaybackGzip(t *testing.T, extensions bool) {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	z.Name = "original.txt"
	if _, err := io.WriteString(z, "payload"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	raw := buf.Bytes()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Equal(data, raw) || r.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("upstream received %q with %q, %v", data, r.Header.Get("Content-Encoding"), err)
		}
		w.WriteHeader(204)
	}))
	defer up.Close()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  billing: {port: -1}\n")
	const bundle = `mappings:
  - request:
      method: POST
      urlPath: /match
      headers: {Content-Encoding: {equalTo: gzip}}
      bodyPatterns: [{equalTo: payload}]
    response: {status: 201, body: 'text:{{request.body}}', transformers: [response-template]}
  - request:
      method: POST
      urlPath: /implicit
      bodyPatterns: [{equalTo: payload}]
    response: {status: 202}
  - request:
      method: POST
      urlPath: /forward
      bodyPatterns: [{equalTo: payload}]
    response: {proxyBaseUrl: UPSTREAM}
`
	for _, svc := range []string{"shop", "billing"} {
		writePlayback(t, dir, svc+"/stub-mappings.yaml", strings.ReplaceAll(bundle, "UPSTREAM", up.URL))
	}
	var base string
	if extensions {
		_, routes := startExtensionFixture(t, dir, "--allow-proxy-origin", up.URL)
		base = routes["Serving shop"]
	} else {
		base = startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1", "--allow-proxy-origin", up.URL)["shop"]
	}
	for _, tc := range []struct {
		path string
		body []byte
		want int
	}{
		{"/match", raw[:len(raw)-1], 400}, {"/match", raw, 201}, {"/implicit", raw, 202}, {"/forward", raw, 204},
	} {
		req, err := http.NewRequest("POST", base+tc.path, bytes.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if tc.path != "/implicit" {
			req.Header.Set("Content-Encoding", "gzip")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tc.want || tc.want == 201 && string(data) != "text:payload" {
			t.Errorf("%s got %d %q %v", tc.path, resp.StatusCode, data, err)
		}
	}
}
