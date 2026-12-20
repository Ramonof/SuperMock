package main

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPlaybackTransfer(t *testing.T)         { checkTransfer(t, false) }
func TestRunnerExtensionsTransfer(t *testing.T) { checkTransfer(t, true) }

func checkTransfer(t *testing.T, java bool) {
	for _, policy := range []string{"always", "never", "body_file"} {
		t.Run(policy, func(t *testing.T) {
			dir := t.TempDir()
			writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
			writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
			writePlayback(t, dir, "shop/__files/value.txt", "{{request.method}}")
			const bundle = `mappings:
  - request: {method: GET, urlPath: /small}
    response: {status: 200, body: GET}
  - request: {method: GET, urlPath: /file}
    response: {status: 200, bodyFileName: value.txt, transformers: [response-template]}
  - request: {method: GET, urlPath: /slow}
    response: {status: 200, body: abcdef, chunkedDribbleDelay: {numberOfChunks: 3, totalDuration: 60}}
  - request: {method: GET, urlPath: /large}
    response: {status: 200, body: LARGE_VALUE}
  - request: {method: GET, urlPath: /empty}
    response: {status: 204}
  - request: {method: ANY, urlPath: /reset}
    response: {status: 205, body: ignored, chunkedDribbleDelay: {numberOfChunks: 2, totalDuration: 12}}
`
			large := strings.Repeat("x", 64<<10)
			data := strings.Replace(bundle, "LARGE_VALUE", large, 1)
			writePlayback(t, dir, "shop/stub-mappings.yaml", data)
			var base, admin string
			if java {
				_, routes := startExtensionFixture(t, dir, "--use-chunked-encoding", policy)
				base, admin = routes["Serving shop"], routes["Serving Runner admin"]
			} else {
				routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1", "--use-chunked-encoding", policy)
				base, admin = routes["shop"], routes["Runner admin"]
			}
			check := func(path, want string, file, compressed bool) {
				t.Helper()
				req, err := http.NewRequest("GET", base+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Accept-Encoding", "identity")
				if compressed {
					req.Header.Set("Accept-Encoding", "gzip")
				}
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				defer resp.Body.Close()
				chunked := policy == "always" || policy == "body_file" && file || compressed && path == "/slow"
				if path == "/empty" {
					if resp.StatusCode != 204 || len(resp.TransferEncoding) != 0 {
						t.Fatal(resp.Status, resp.TransferEncoding)
					}
					return
				}
				raw, err := io.ReadAll(resp.Body)
				if err != nil {
					t.Fatal(err)
				}
				if chunked {
					if len(resp.TransferEncoding) != 1 || resp.TransferEncoding[0] != "chunked" || resp.ContentLength != -1 {
						t.Errorf("%s: expected chunked, got %v, length %d", path, resp.TransferEncoding, resp.ContentLength)
					}
				} else if len(resp.TransferEncoding) != 0 || resp.ContentLength != int64(len(raw)) {
					t.Errorf("%s: expected length %d, got %v, length %d", path, len(raw), resp.TransferEncoding, resp.ContentLength)
				}
				if compressed {
					z, err := gzip.NewReader(bytes.NewReader(raw))
					if err != nil {
						t.Fatal(err)
					}
					raw, err = io.ReadAll(z)
					z.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
				if resp.StatusCode != 200 || string(raw) != want {
					t.Fatalf("%s: status %d, body has %d bytes, want %d", path, resp.StatusCode, len(raw), len(want))
				}
			}
			check("/small", "GET", false, false)
			check("/file", "GET", true, false)
			check("/large", large, false, false)
			check("/large", large, false, true)
			check("/slow", "abcdef", false, false)
			check("/slow", "abcdef", false, true)
			check("/empty", "", false, false)
			for _, method := range []string{"GET", "HEAD"} {
				req, err := http.NewRequest(method, base+"/reset", nil)
				if err != nil {
					t.Fatal(err)
				}
				req.Header.Set("Accept-Encoding", "gzip")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || resp.StatusCode != 205 || len(body) != 0 || resp.ContentLength > 0 || len(resp.TransferEncoding) > 0 || resp.Header.Get("Content-Encoding") != "" {
					t.Errorf("%s reset: %s, length %d, bytes %d, transfer %v, headers %v, err %v", method, resp.Status, resp.ContentLength, len(body), resp.TransferEncoding, resp.Header, err)
				}
			}
			if policy == "body_file" {
				writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(data, "value.txt", "missing.txt", 1))
				playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
				check("/file", "GET", true, true)
				writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(data, "bodyFileName: value.txt", "body: GET", 1))
				playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
				check("/file", "GET", false, false)
				writePlayback(t, dir, "shop/stub-mappings.yaml", data)
				playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
				check("/file", "GET", true, false)
			}
		})
	}
}

func TestPlaybackTransferFlags(t *testing.T) {
	for _, serve := range []bool{false, true} {
		for _, value := range []string{"", "sometimes", "file", "always,never"} {
			if _, err := playbackFlags([]string{"--use-chunked-encoding=" + value}, io.Discard, serve); err == nil {
				t.Error("accepted", value)
			}
		}
	}
}
