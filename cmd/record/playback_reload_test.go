package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func playbackBody(body string) string {
	return "mappings:\n  - request: {method: GET, urlPath: /}\n    response: {status: 200, body: " + body + "}\n"
}

func TestPlaybackManualReloadIndependentServices(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  a: {name: Orders, port: -1}\n  b: {name: Cart, port: -1}\n")
	writePlayback(t, dir, "a/stub-mappings.yaml", playbackBody("first"))
	writePlayback(t, dir, "b/stub-mappings.yaml", playbackYAML)
	urls := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	admin := urls["Runner admin"] + "/v1/serve/reload"
	cart := urls["Cart"] + "/cart"
	orders := urls["Orders"] + "/"
	reload := func(code int, a, b string) {
		t.Helper()
		data := playbackRequest(t, "POST", admin, "", code)
		var report struct {
			Results []reloadResult `json:"results"`
		}
		if err := json.Unmarshal([]byte(data), &report); err != nil || len(report.Results) != 2 {
			t.Fatal(err, data)
		}
		for i, want := range []string{a, b} {
			result := report.Results[i]
			if result.Service != []string{"Orders", "Cart"}[i] || result.Outcome != want || (result.Error != "") != (want == "failed") {
				t.Fatal(data)
			}
		}
	}
	playbackRequest(t, "GET", admin, "", 405)
	playbackRequest(t, "POST", urls["Orders"]+"/v1/serve/reload", "", 404)
	playbackRequest(t, "POST", cart, "apple", 202)
	reload(200, "unchanged", "unchanged")
	playbackRequest(t, "GET", cart, "", 200)
	writePlayback(t, dir, "a/stub-mappings.yaml", playbackBody("second"))
	writePlayback(t, dir, "b/stub-mappings.yaml", "mappings: [")
	reload(500, "reloaded", "failed")
	if got := playbackRequest(t, "GET", orders, "", 200); got != "second" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", cart, "", 200)
	writePlayback(t, dir, "b/stub-mappings.yaml", strings.Replace(playbackYAML, "added", "changed", 1))
	reload(200, "unchanged", "reloaded")
	playbackRequest(t, "GET", cart, "", 404)
	if got := playbackRequest(t, "POST", cart, "apple", 202); got != "changed" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "a/stub-mappings.yaml", "mappings: []")
	reload(200, "reloaded", "unchanged")
	playbackRequest(t, "GET", orders, "", 404)
}

func TestPlaybackInFlightRequestKeepsSnapshot(t *testing.T) {
	dir := t.TempDir()
	service := &playbackService{config: filepath.Join(dir, "wiremock.yaml"), key: "orders"}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	service.current.Store(&playbackSnapshot{handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(201)
	})})
	old := httptest.NewRecorder()
	go func() { defer close(done); service.ServeHTTP(old, httptest.NewRequest("GET", "/", nil)) }()
	<-started
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackBody("second"))
	if changed, err := service.reload(); err != nil || !changed {
		close(release)
		t.Fatal(changed, err)
	}
	next := httptest.NewRecorder()
	service.ServeHTTP(next, httptest.NewRequest("GET", "/", nil))
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("original request not completed")
	}
	if old.Code != 201 || next.Body.String() != "second" {
		t.Fatal(old.Code, next.Body.String())
	}
}

func TestPlaybackAdminRejectsCrossOrigin(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/serve/reload", nil)
	r.Header.Set("Origin", "https://other.example")
	new(playbackGroup).ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
