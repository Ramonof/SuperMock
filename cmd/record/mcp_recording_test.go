package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func startTestCapture(t *testing.T, s *mcpTestSession, target, destination string) string {
	t.Helper()
	got := s.call("start_recording", map[string]any{"baseUrl": target, "destination": destination}, false)
	var capture struct {
		Active    bool
		ProxyURL  string
		ProxyPort int
	}
	if json.Unmarshal([]byte(got), &capture) != nil || !capture.Active || capture.ProxyPort <= 0 || !strings.HasPrefix(capture.ProxyURL, fmt.Sprintf("http://127.0.0.1:%d/", capture.ProxyPort)) {
		t.Fatal(got)
	}
	return capture.ProxyURL
}

func TestMCPRecordingProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/base/orders?id=2" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("wrong target or credentials forwarded")
		}
		w.WriteHeader(201)
		fmt.Fprint(w, "created")
	}))
	defer upstream.Close()
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) { t.Error("count-only recording must not persist") }, "--allow-http-origin="+upstream.URL)
	empty := map[string]any{}
	if got := s.call("get_recording_status", empty, false); got != `{"active":false}` {
		t.Fatal(got)
	}
	s.call("stop_recording", empty, true)
	for _, in := range []map[string]any{{"baseUrl": "https://example.org"}, {"baseUrl": upstream.URL + "?q=q"}, {"baseUrl": upstream.URL, "destination": "cloud:../users"}} {
		s.call("start_recording", in, true)
	}
	proxy := startTestCapture(t, s, upstream.URL+"/base", "")
	s.call("start_recording", map[string]any{"baseUrl": upstream.URL}, true)
	addr := proxy[:strings.LastIndex(proxy, "/")]
	res, err := http.Get(addr + "/orders?id=2")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatal(res.StatusCode)
	}
	args := map[string]any{"absoluteUrl": proxy + "/orders?id=2", "method": "POST", "body": "test", "headers": map[string]string{"Authorization": "Bearer test", "Cookie": "x=y"}}
	got := s.call("make_http_request", args, false)
	if !strings.Contains(got, `"status":201`) || !strings.Contains(got, `"body":"created"`) {
		t.Fatal(got)
	}
	if got := s.call("get_recording_status", empty, false); !strings.Contains(got, `"recorded":1`) {
		t.Fatal(got)
	}
	if got := s.call("stop_recording", empty, false); got != `{"recorded":1,"saved":0}` {
		t.Fatal(got)
	}
	s.call("make_http_request", args, true)
	if res, err := http.Get(proxy + "/orders"); err == nil {
		res.Body.Close()
		t.Fatal("proxy still open")
	}
	if next := startTestCapture(t, s, upstream.URL, ""); next == proxy {
		t.Fatal("proxy address reused")
	}
}

func checkMCPRecording(t *testing.T, api string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "sensitive")
		fmt.Fprint(w, "session result")
	}))
	defer upstream.Close()
	session := openMCPSession(t, api, "--allow-http-origin="+upstream.URL)
	var project mockAPI
	got := session.call("create_mock_api", map[string]any{"name": "recording-" + strings.TrimPrefix(upstream.URL, "http://")}, false)
	if json.Unmarshal([]byte(got), &project) != nil || project.ID == "" {
		t.Fatal(got)
	}
	proxy := startTestCapture(t, session, upstream.URL, "cloud:"+project.ID)
	for i := 0; i < 2; i++ {
		got := session.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": proxy + "/recorded"}, false)
		if !strings.Contains(got, `"status":200`) {
			t.Fatal(got)
		}
	}
	event := map[string]any{
		"request":  map[string]any{"method": "POST", "url": "/manual?id=4", "body": "hello", "headers": map[string]string{"Authorization": "private-token"}},
		"response": map[string]any{"status": 201, "bodyAsBase64": "AP8=", "headers": map[string]any{"set-cookie": []string{"session=private-token", "theme=private-token"}, "X-Sample": []string{"1, 2", "3", "3"}}},
	}
	if got := session.call("capture_record_event", event, false); !strings.Contains(got, "created") {
		t.Fatal(got)
	}
	if got := session.call("capture_record_event", event, false); !strings.Contains(got, "ignored") {
		t.Fatal(got)
	}
	if got := session.call("stop_recording", map[string]any{}, false); got != `{"recorded":4,"saved":2}` {
		t.Fatal(got)
	}
	replayed := session.call("make_http_request", map[string]any{"method": "POST", "absoluteUrl": api + "/projects/" + project.ID + "/manual?id=4", "body": "hello"}, false)
	if !strings.Contains(replayed, `"status":201`) || !strings.Contains(replayed, `"bodyAsBase64":"AP8="`) || !strings.Contains(replayed, `"X-Sample":["1, 2","3","3"]`) || strings.Contains(replayed, "Set-Cookie") || strings.Contains(replayed, "private-token") {
		t.Fatal(replayed)
	}
	res, err := http.Get(api + "/projects/" + project.ID + "/recorded")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 || string(data) != "session result" || res.Header.Get("Set-Cookie") != "" {
		t.Fatal(err, res.StatusCode, string(data))
	}
}
