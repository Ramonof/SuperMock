package runnerproxy

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
)

func TestRecordingOriginAcrossReadBoundaries(t *testing.T) {
	base, _ := url.Parse("https://api.example/v2")
	r := NewOriginRewrite(base, "127.0.0.1:12345", "http")
	for _, tc := range []struct{ input, want string }{
		{`{"next":"HTTPS://API.EXAMPLE:443/v2/a?q=1#next"}`, `{"next":"http://127.0.0.1:12345/a?q=1#next"}`},
		{"<//api.example/v2?q>", "<//127.0.0.1:12345?q>"},
		{"host=api.example", "host=127.0.0.1:12345"},
		{"https://api.example/v22", "http://127.0.0.1:12345/v22"},
		{"https://sub.api.example https://api.example.dev https://api.example:444/a https://api.example@other", "https://sub.api.example https://api.example.dev https://api.example:444/a https://api.example@other"},
		{"truncated https://api.examp", "truncated https://api.examp"},
	} {
		var w bytes.Buffer
		err := r.CopyBody(&w, iotest.OneByteReader(strings.NewReader(tc.input)), true)
		if err != nil || w.String() != tc.want {
			t.Fatalf("%q got %q, want %q, err %v", tc.input, w.String(), tc.want, err)
		}
	}
}

func TestRecordingOriginOpaqueBodies(t *testing.T) {
	base, _ := url.Parse("https://api.example")
	r := NewOriginRewrite(base, "localhost:8000", "http")
	for _, tc := range []struct {
		media, coding string
		status        int
	}{
		{"application/octet-stream", "", 200}, {"text/plain", "gzip", 200}, {"text/plain; charset=utf-16", "", 200}, {"text/plain", "", 206},
	} {
		h := http.Header{"Location": {"https://api.example/image"}, "Content-Type": {tc.media}, "Content-Length": {"19"}, "Content-Encoding": {tc.coding}}
		var w bytes.Buffer
		if err := r.CopyBody(&w, strings.NewReader("https://api.example"), r.Prepare(h, "GET", tc.status)); err != nil {
			t.Fatal(err)
		}
		if h.Get("Location") != "http://localhost:8000/image" || h.Get("Content-Length") != "19" || w.String() != "https://api.example" {
			t.Fatal(h, w.String())
		}
	}
}
