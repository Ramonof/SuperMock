package rest

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalResponseCapture(t *testing.T) {
	h := http.Header{"Content-Type": {"application/json"}, "Vary": {"Accept", "Origin"}, "Authorization": {"secret"}, "Set-Cookie": {"secret"}, "X-Key": {"secret"}, "Connection": {"ETag"}, "Etag": {"secret"}}
	var c journalCapture
	if c.response(h, []byte("text"), true) != nil {
		t.Fatal("default capture")
	}
	c.recordResponses = true
	got := c.response(h, []byte("text"), true)
	if got == nil || len(got.Headers) != 2 || len(got.Headers.Values("Vary")) != 2 || !got.Proxied || len(h) != 7 {
		t.Fatal(got, h)
	}
	for _, body := range [][]byte{{0}, {255}, make([]byte, maxJournalBody+1)} {
		if c.response(nil, body, true) != nil {
			t.Fatal("captured invalid body", len(body))
		}
	}
	for name, value := range map[string]string{"Content-Encoding": "gzip", "Cache-Control": strings.Repeat("a", 16384), "Vary": "bad\nvalue"} {
		if c.response(http.Header{name: {value}}, []byte("abc"), true) != nil {
			t.Fatal(name)
		}
	}
	stub := models.RestStub{Type: "base64", ResponseBody: "AP8=", ResponseHeaders: `{"Set-Cookie":"secret","Content-Type":"image/png"}`}
	if c.recordedProxyResponse(stub) != nil {
		t.Fatal("binary capture")
	}
	c.responseBinary = true
	if c.response(nil, make([]byte, maxJournalBody+1), true) != nil {
		t.Fatal("oversized")
	}
	out := c.recordedProxyResponse(stub)
	if out == nil || !out.Proxied || len(out.Body) != 2 {
		t.Fatal(out)
	}
	b, err := json.Marshal(wireEvent(models.WireJournalEntry{Response: out}))
	if err != nil || strings.Contains(string(b), "secret") || !strings.Contains(string(b), `"base64Body":"AP8="`) {
		t.Fatal(string(b), err)
	}
}
