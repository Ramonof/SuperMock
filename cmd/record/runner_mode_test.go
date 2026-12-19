package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type runnerLines chan string

func (lines runnerLines) Write(p []byte) (int, error) { lines <- string(p); return len(p), nil }
func (lines runnerLines) addr(t *testing.T, prefix string) string {
	t.Helper()
	select {
	case line := <-lines:
		if !strings.HasPrefix(line, prefix+" at ") {
			t.Fatal(line)
		}
		return strings.TrimSpace(strings.TrimPrefix(line, prefix+" at "))
	case <-time.After(5 * time.Second):
		t.Fatal("no endpoint for", prefix)
	}
	return ""
}

func startManagedForTest(t *testing.T, dir string) (runnerLines, string, string) {
	t.Helper()
	for _, key := range []string{"WMC_RUN_CONFIG", "WMC_RECORD_MANY_CONFIG", "WMC_RUN_PROFILE", "WMC_RECORD_MANY_PROFILE", "WMC_RECORD_MANY_INCLUDE_SERVICES", "WMC_RECORD_MANY_IMPORT_CONFIG_FILE"} {
		t.Setenv(key, "")
	}
	t.Setenv("WMC_RUN_WIREMOCK_DIR", dir)
	t.Setenv("WMC_RECORD_MANY_WIREMOCK_DIR", dir)
	t.Setenv("WMC_ADMIN_PORT", "-1")
	lines := make(runnerLines, 20)
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	done := make(chan error, 1)
	go func() { err := runManaged(ctx, "serve", lines, io.Discard); done <- err; close(lines) }()
	t.Cleanup(func() {
		stop()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("runner did not stop")
		}
	})
	base := lines.addr(t, "Serving orders")
	return lines, base, lines.addr(t, "Serving Runner admin")
}
func putMode(t *testing.T, admin, body string, status int) {
	t.Helper()
	req, err := http.NewRequest("PUT", admin+"/v1/mode", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != status {
		t.Fatal(body, resp.StatusCode, string(data), err)
	}
}

func TestRunnerSwitchRecordAndServe(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "recorded") }))
	defer upstream.Close()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", fmt.Sprintf("services:\n  orders: {port: -1, path: orders, target: %s}\n", upstream.URL))
	writePlayback(t, dir, "orders/stub-mappings.yaml", "mappings: []")
	lines, base, admin := startManagedForTest(t, dir)
	playbackRequest(t, "GET", base+"/live", "", 404)
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	putMode(t, admin, `{"mode":"record-many","config":{"local":"true","max-batch-requests":"100","max-batch-bytes":"128 MB","include-services":"orders"}}`, 200)
	proxy := lines.addr(t, "Recording orders")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 404)
	playbackRequest(t, "GET", proxy+"/one", "", 200)
	playbackRequest(t, "POST", admin+"/v1/record-many/flush", "", 200)
	playbackRequest(t, "GET", proxy+"/two", "", 200)
	putMode(t, admin, `{"mode":"serve","config":{"watch":"true"}}`, 200)
	base = lines.addr(t, "Serving orders")
	upstream.Close()
	for _, path := range []string{"/one", "/two"} {
		if got := playbackRequest(t, "GET", base+path, "", 200); got != "recorded" {
			t.Fatal(got)
		}
	}
	playbackRequest(t, "POST", admin+"/v1/record-many/flush", "", 404)
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
}

func TestRunnerSwitchValidationAndRollback(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	lines, base, admin := startManagedForTest(t, dir)
	playbackRequest(t, "POST", base+"/cart", "apple", 202)
	for _, body := range []string{`{"mode":"run"}`, `{"mode":"serve","config":{"wiremock-dir":"elsewhere"}}`, `{"mode":"serve","config":{"admin-port":"7777"}}`, `{"mode":"serve","config":{"watch":true}}`, `{"mode":"serve","error":true}`, `{"mode":"serve"}{}`, `{"mode":"record-many","config":{"max-batch-bytes":"X"}}`, strings.Repeat(" ", 17000) + `{"mode":"serve"}`} {
		putMode(t, admin, body, 400)
	}
	playbackRequest(t, "GET", base+"/cart", "", 200)
	playbackRequest(t, "GET", admin+"/v1/mode", "", 405)
	playbackRequest(t, "PUT", admin+"/v1/mode", "", 415)
	taken, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	writePlayback(t, dir, "wiremock-busy.yaml", fmt.Sprintf("services:\n  orders: {port: %d}\n", taken.Addr().(*net.TCPAddr).Port))
	putMode(t, admin, `{"mode":"serve","config":{"profile":"busy"}}`, 500)
	restored := lines.addr(t, "Serving orders")
	playbackRequest(t, "GET", restored+"/cart", "", 200)
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
}

func TestRunnerSwitchFirstBatchCreatesBundle(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "first") }))
	defer upstream.Close()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", fmt.Sprintf("services:\n  orders: {port: -1, path: orders, target: %s}\n", upstream.URL))
	t.Setenv("WMC_RUN_WATCH", "true")
	lines, _, admin := startManagedForTest(t, dir)
	putMode(t, admin, `{"mode":"record-many","config":{"local":"true","max-batch-requests":"10"}}`, 200)
	proxy := lines.addr(t, "Recording orders")
	playbackRequest(t, "GET", proxy+"/fresh", "", 200)
	if data, err := os.ReadFile(filepath.Join(dir, "orders", "stub-mappings.yaml")); err != nil || strings.TrimSpace(string(data)) != "mappings: []" {
		t.Fatal("expected a pending first batch", err)
	}
	putMode(t, admin, `{"mode":"serve","config":{"watch":"false"}}`, 200)
	base := lines.addr(t, "Serving orders")
	upstream.Close()
	if got := playbackRequest(t, "GET", base+"/fresh", "", 200); got != "first" {
		t.Fatal(got)
	}
}
