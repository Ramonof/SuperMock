package httpdelivery

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipNegotiation(t *testing.T) {
	for _, s := range []string{"gzip", "GZIP", "br, gzip; q=0.001", "gzip;Q=1.000, deflate", "gzip;q=1"} {
		if !acceptsGzip(http.Header{"Accept-Encoding": {"br", s}}) {
			t.Error("not accepted", s)
		}
	}
	for _, s := range []string{"", "*", "x-gzip", "br", "gzip;q=0", "gzip;q=0.000", "gzip;q=-1", "gzip;q=1.1", "gzip;q=0.0001", "gzip;q=1;bad=1", "gzip;foo", "gzip;q=abc", "gzip;q=01"} {
		if acceptsGzip(http.Header{"Accept-Encoding": {s}}) {
			t.Error("accepted", s)
		}
	}
}

func TestGzipContentNegotiationAndFlush(t *testing.T) {
	for _, encoding := range []string{"gzip", "identity"} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Accept-Encoding", encoding)
		out := httptest.NewRecorder()
		ServeGzip(out, req, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", "6")
			w.Header().Set("ETag", `W/"version"`)
			w.Header().Set("Vary", "Origin, Accept-Encoding")
			w.WriteHeader(201)
			w.WriteHeader(500)
			for _, s := range []string{"abc", "def"} {
				if _, err := io.WriteString(w, s); err != nil {
					t.Fatal(err)
				}
				if err := http.NewResponseController(w).Flush(); err != nil {
					t.Fatal(err)
				}
				if !out.Flushed || out.Body.Len() == 0 {
					t.Fatal("chunk was buffered")
				}
			}
		}))
		resp := out.Result()
		defer resp.Body.Close()
		if resp.StatusCode != 201 || resp.Header.Get("Content-Type") != "text/plain; charset=utf-8" || len(resp.Header.Values("Vary")) != 1 {
			t.Fatal(resp.StatusCode, resp.Header)
		}
		var body io.Reader = resp.Body
		if encoding == "gzip" {
			if resp.Header.Get("ETag") != `W/"version--gzip"` || resp.Header.Get("Content-Length") != "" {
				t.Fatal(resp.Header)
			}
			z, err := gzip.NewReader(body)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			body = z
		} else if resp.Header.Get("ETag") != `W/"version"` || resp.Header.Get("Content-Length") != "6" {
			t.Fatal(resp.Header)
		}
		if data, err := io.ReadAll(body); err != nil || string(data) != "abcdef" {
			t.Error(string(data), err)
		}
	}
}

func TestGzipExclusions(t *testing.T) {
	for _, tc := range []struct {
		method     string
		status     int
		key, value string
	}{
		{"OPTIONS", 200, "", ""}, {"HEAD", 200, "", ""}, {"GET", 204, "", ""}, {"GET", 205, "", ""}, {"GET", 304, "", ""}, {"GET", 206, "", ""},
		{"GET", 200, "Content-Type", "image/png"}, {"GET", 200, "Content-Type", "text/event-stream; charset=utf-8"},
		{"GET", 200, "Content-Type", "application/zip"}, {"GET", 200, "Cache-Control", "public, No-Transform"},
		{"GET", 200, "Content-Range", "bytes 0-2/10"}, {"GET", 200, "Content-Encoding", "br"},
		{"GET", 200, "Range", "bytes=0-2"}, {"GET", 200, "request-cache", "no-transform"},
	} {
		r := httptest.NewRequest(tc.method, "/", nil)
		r.Header.Set("Accept-Encoding", "gzip")
		w := httptest.NewRecorder()
		switch tc.key {
		case "Range":
			r.Header.Set(tc.key, tc.value)
		case "request-cache":
			r.Header.Set("Cache-Control", tc.value)
		case "":
		default:
			w.Header().Set(tc.key, tc.value)
		}
		ServeGzip(w, r, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			if tc.status == 200 && tc.method != "HEAD" {
				io.WriteString(w, "abc")
			}
		}))
		if w.Code != tc.status || w.Header().Get("Content-Encoding") == "gzip" || strings.Contains(w.Body.String(), "\x1f\x8b") {
			t.Error(tc, w.Header(), w.Code)
		}
	}
}

func TestGzipConditionalHeaders(t *testing.T) {
	for _, tc := range []struct {
		method, header, value, want, etag string
		disabled                          bool
	}{
		{"GET", "If-None-Match", `W/"a,b--gzip", "v1--gzip", "x"`, `W/"a,b", "v1", "x"`, `"v1--gzip"`, false},
		{"GET", "If-Match", `W/"v1--gzip"`, `W/"v1"`, `"v1--gzip"`, false},
		{"GET", "If-None-Match", `"v1", "prefix-v1--gzip"`, `"v1", "prefix-v1"`, `"v1"`, false},
		{"GET", "If-None-Match", `"v1--GZIP"`, `"v1--GZIP"`, `"v1"`, false},
		{"HEAD", "If-None-Match", `"v1--gzip"`, `"v1"`, `"v1"`, false},
		{"GET", "If-Range", `"v1--gzip"`, `"v1--gzip"`, `"v1"`, false},
		{"GET", "If-None-Match", `"v1--gzip"`, `"v1--gzip"`, `"v1"`, true},
	} {
		req := httptest.NewRequest(tc.method, "/", nil)
		req.Header[tc.header] = []string{`"old"`, tc.value}
		req.Header.Set("Accept-Encoding", "identity")
		rec := httptest.NewRecorder()
		ServeHTTP(rec, req, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if vals := r.Header.Values(tc.header); len(vals) != 2 || vals[0] != `"old"` || vals[1] != tc.want {
				t.Fatal(tc, vals)
			}
			w.Header().Set("ETag", `"v1"`)
			w.WriteHeader(304)
		}), "always", tc.disabled)
		if req.Header.Values(tc.header)[1] != tc.value || rec.Header().Get("ETag") != tc.etag || rec.Header().Get("Content-Encoding") != "" || rec.Code != 304 || rec.Body.Len() != 0 {
			t.Fatal(tc, req.Header, rec)
		}
	}
}
