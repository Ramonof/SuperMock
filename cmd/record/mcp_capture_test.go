package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestMCPManualCapture(t *testing.T) {
	target := "https://example.invalid"
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected API call") }, "--allow-http-origin="+target)
	req := map[string]any{"url": "/orders?id=1", "method": "POST", "body": "data"}
	res := map[string]any{"status": 201, "bodyAsBase64": "AP8="}
	event := map[string]any{"request": req, "response": res}
	s.call("capture_record_event", event, true)
	startTestCapture(t, s, target, "")
	for _, path := range []string{"//other.org/path", "https://other.org/path", "/../admin", "/%2e/secret", "/%zz", "/a#b"} {
		req["url"] = path
		s.call("capture_record_event", event, true)
	}
	req["url"] = "/orders?id=1"
	res["body"] = "conflict"
	s.call("capture_record_event", event, true)
	delete(res, "body")
	res["status"] = 101
	s.call("capture_record_event", event, true)
	res["status"] = 201
	res["headers"] = map[string]string{"X-Test": "invalid\nheader"}
	s.call("capture_record_event", event, true)
	delete(res, "headers")
	if got := s.call("capture_record_event", event, false); !strings.Contains(got, "captured") {
		t.Fatal(got)
	}
	if got := s.call("stop_recording", map[string]any{}, false); got != `{"recorded":1,"saved":0}` {
		t.Fatal(got)
	}
	s.call("capture_record_event", event, true)
}

func TestMCPManualCaptureAdditionalMethods(t *testing.T) {
	target := "https://example.invalid"
	s := connectMCP(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected API call") }, "--allow-http-origin="+target)
	startTestCapture(t, s, target, "")
	for _, method := range []string{"TRACE", "QUERY", "ANY", "CONNECT"} {
		req := map[string]any{"url": "/lookup", "method": method}
		if method == "QUERY" {
			req["body"] = "sku=abc"
		}
		event := map[string]any{"request": req, "response": map[string]any{"status": 200, "body": "offline " + method}}
		reject := method == "ANY" || method == "CONNECT"
		if got := s.call("capture_record_event", event, reject); !reject && !strings.Contains(got, "captured") {
			t.Fatal(got)
		}
	}
	if got := s.call("stop_recording", map[string]any{}, false); got != `{"recorded":2,"saved":0}` {
		t.Fatal(got)
	}
}
