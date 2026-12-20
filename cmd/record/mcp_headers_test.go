package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestMCPHeaderArraysFromHTTPToCapture(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.Equal(r.Header.Values("X-Test"), []string{"a", "b,c", "a"}) || r.Header.Get("X-One") != "one" || r.Header.Get("Authorization") != "" {
			t.Error("wrong request headers", r.Header)
		}
		w.Header().Add("Link", "first, second")
		w.Header().Add("Link", "third")
		w.Header().Add("Set-Cookie", "session=hidden")
		w.Header().Add("Set-Cookie", "user=hidden")
		w.WriteHeader(201)
		io.WriteString(w, "created")
	}))
	defer up.Close()
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/projects/42/chaos":
			io.WriteString(w, "{}")
		case "/api/v1/projects/42/wiremock/recordings":
			raw, err := io.ReadAll(r.Body)
			if err != nil || strings.Contains(string(raw), "hidden") || strings.Contains(string(raw), "Set-Cookie") || !strings.Contains(string(raw), `"Link":["first, second","third"]`) {
				t.Errorf("unexpected recorded event %s (%v)", raw, err)
			}
			io.WriteString(w, `{"changed":1}`)
		default:
			t.Error(r.URL)
		}
	}, "--allow-http-origin="+up.URL)
	startTestCapture(t, s, up.URL, "cloud:42")
	args := map[string]any{"method": "GET", "absoluteUrl": up.URL, "headers": map[string]any{"X-Test": []string{"a", "b,c", "a"}, "X-One": "one"}}
	got := s.call("make_http_request", args, false)
	var result map[string]any
	if err := json.Unmarshal([]byte(got), &result); err != nil {
		t.Fatal(err)
	}
	event := map[string]any{"request": map[string]any{"method": "GET", "url": "/test", "headers": args["headers"]}, "response": result}
	if got := s.call("capture_record_event", event, false); !strings.Contains(got, "created") {
		t.Fatal(got)
	}
	for _, bad := range []map[string]any{
		{"X-Test": []string{}}, {"X-Test": []any{"ok", nil}}, {"X-Test": []any{"ok", 4}}, {"X-Test": []string{"ok", "bad\r\nvalue"}},
		{"X-Test": "a", "x-test": []string{"b"}}, {"bad name": "v"}, {"X-Test": map[string]any{"a": "b"}},
	} {
		args["headers"] = bad
		s.call("make_http_request", args, true)
		result["headers"] = bad
		s.call("capture_record_event", event, true)
	}
	args["headers"] = map[string]any{"host": []string{"other.test"}}
	s.call("make_http_request", args, true)
	if got := s.call("stop_recording", map[string]any{}, false); got != `{"recorded":1,"saved":1}` {
		t.Fatal(got)
	}
}
