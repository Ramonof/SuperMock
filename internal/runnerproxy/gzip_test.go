package runnerproxy

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func gzipBytes(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Name = "original"
	if _, err := io.WriteString(z, s); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRunnerGzipLimitsAndChecksums(t *testing.T) {
	payload := strings.Repeat("a", 128)
	raw := gzipBytes(t, payload)
	corrupt := bytes.Clone(raw)
	corrupt[len(raw)-8] ^= 1
	for _, tc := range []struct {
		name, encoding string
		body           []byte
		limit          int64
		status         int
		want           string
	}{
		{"exact", "GZip", raw, 128, 0, payload},
		{"implicit", "", raw, 128, 0, payload},
		{"alias", "x-gzip", raw, 128, 0, payload},
		{"joined", "gzip", append(bytes.Clone(raw), gzipBytes(t, "b")...), 129, 0, payload + "b"},
		{"expansion", "gzip", raw, 127, 413, ""},
		{"compressed", "gzip", gzipBytes(t, ""), 12, 413, ""},
		{"checksum", "gzip", corrupt, 128, 400, ""},
		{"truncated", "", raw[:len(raw)-2], 128, 400, ""},
		{"bad", "gzip", []byte("plain"), 128, 400, ""},
		{"short", "", []byte("a"), 128, 0, "a"},
		{"binary", "", []byte("\x1f\x00payload"), 128, 0, "\x1f\x00payload"},
		{"other", "br", raw, 128, 0, string(raw)},
		{"stacked", "gzip, br", raw, 128, 0, string(raw)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/", bytes.NewReader(tc.body))
			req.ContentLength = -1
			if tc.encoding != "" {
				req.Header.Set("Content-Encoding", tc.encoding)
			}
			r, status := decodeGzip(req, tc.limit)
			if status != tc.status {
				t.Fatalf("got %d, want %d", status, tc.status)
			}
			if status != 0 {
				return
			}
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != tc.want || r.Header.Get("Content-Encoding") != tc.encoding {
				t.Fatal(data, err)
			}
		})
	}
}

func TestRunnerGzipForwardAfterTransformation(t *testing.T) {
	raw := gzipBytes(t, "before")
	req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
	req.Header.Set("Content-Encoding", "gzip")
	r, status := DecodeGzip(req)
	if status != 0 || r.ContentLength != 6 {
		t.Fatal(status)
	}
	ctx := ListenerContext(r)
	same, err := outboundBody(ctx, r.Header, []byte("before"))
	if err != nil || !bytes.Equal(same, raw) {
		t.Fatal("recompressed original body")
	}
	plain, err := outboundBody(ctx, http.Header{}, []byte("before"))
	if err != nil || string(plain) != "before" {
		t.Fatal("removing encoding retained compression")
	}
	enc, err := outboundBody(ctx, r.Header, []byte("after"))
	if err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(bytes.NewReader(enc))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	data, err := io.ReadAll(z)
	if err != nil || string(data) != "after" {
		t.Fatal(string(data), err)
	}
}

func TestProxyGzipRewriteLimits(t *testing.T) {
	base, _ := url.Parse("https://api.example")
	rewrite := NewOriginRewrite(base, "127.0.0.1:4455", "http")
	raw := gzipBytes(t, base.String())
	corrupt := bytes.Clone(raw)
	corrupt[len(raw)-8] ^= 1
	for _, tc := range []struct {
		name    string
		payload []byte
		limit   int64
		want    string
	}{
		{"exact limit", raw, 21, "http://127.0.0.1:4455"},
		{"expanded links", raw, 20, ""},
		{"expanded input", gzipBytes(t, strings.Repeat("x", 2049)), 2048, ""},
		{"corrupt", corrupt, 64, ""},
		{"truncated", raw[:len(raw)-1], 64, ""},
		{"invalid header", []byte("bad"), 64, ""},
		{"multi member", append(bytes.Clone(raw), gzipBytes(t, "/x")...), 23, "http://127.0.0.1:4455/x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dst bytes.Buffer
			err := rewrite.copyRewrittenGzip(&dst, bytes.NewReader(tc.payload), tc.limit)
			if tc.want == "" {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			z, err := gzip.NewReader(&dst)
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			data, err := io.ReadAll(z)
			if err != nil || string(data) != tc.want {
				t.Fatal(string(data), err)
			}
		})
	}
}

func TestProxyGzipEligibility(t *testing.T) {
	base, _ := url.Parse("https://api.example")
	rewrite := NewOriginRewrite(base, "localhost:8000", "http")
	for _, tc := range []struct {
		encoding []string
		media    string
		status   int
		want     bool
	}{
		{[]string{"X-Gzip"}, "application/json", 200, true},
		{[]string{"gzip"}, "application/octet-stream", 200, false},
		{[]string{"gzip"}, "text/plain", 206, false},
		{[]string{"gzip", "br"}, "text/plain", 200, false},
		{[]string{"gzip, gzip"}, "text/plain", 200, false},
	} {
		h := http.Header{"Content-Type": {tc.media}, "Content-Encoding": tc.encoding, "Etag": {"original"}}
		if got := rewrite.prepare(h, "GET", tc.status, true); got != tc.want || (h.Get("ETag") == "") != tc.want {
			t.Errorf("%+v: %v %v", tc, got, h)
		}
	}
}
