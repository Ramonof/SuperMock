package app

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the actual CLI against the PostgreSQL-backed workspace routes.
// The editor creates the mapping, but only a reader token reaches the CLI.
func checkRunnerDelivery(t *testing.T, router http.Handler, call mappingCall, editor, reader, id string) {
	t.Helper()
	events := make(chan string, 3)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		events <- r.Method + " " + r.URL.Path + " " + string(body)
		w.WriteHeader(204)
	}))
	defer target.Close()
	base := "/api/v1/mock-apis/" + id
	const limits = `{"rateLimits":{"shared":{"rate":1,"unit":"hours"}},"default":"shared"}`
	call("PUT", base+"/settings/rateLimits", reader, limits, 403)
	call("PUT", base+"/settings/rateLimits", editor, limits, 200)
	call("POST", base+"/mappings", editor, `{
        "request":{"method":"POST","urlPath":"/pay"},
        "response":{"status":202,"transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"shared"}},
        "postServeActions":{"webhook":{"method":"POST","url":"`+target.URL+`/event/{{originalRequest.query.ref}}","body":"{{originalRequest.body}}"}}
    }`, 201)
	call("POST", base+"/mappings", editor, `{"request":{"method":"GET","urlPath":"/other"},"response":{"status":200}}`, 201)

	server := httptest.NewServer(router)
	defer server.Close()
	dir := t.TempDir()
	manifest := filepath.Join(dir, "wiremock.yaml")
	if err := os.WriteFile(manifest, []byte(fmt.Sprintf("api: %s\nservices:\n  shop: {type: unstructured, project: %s, port: -1}\n", server.URL, id)), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	bin := filepath.Join(dir, "supermock.exe")
	if data, err := exec.CommandContext(ctx, "go", "build", "-o", bin, "./record").CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	pull := exec.CommandContext(ctx, bin, "mock-apis", "pull", "--config", manifest, "--include-rate-limits", "shop")
	pull.Env = append(os.Environ(), "SUPERMOCK_TOKEN="+reader)
	if data, err := pull.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	cmd := exec.CommandContext(ctx, bin, "run", "--config", manifest, "--allow-webhook-origin", target.URL)
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			t.Log(log.String())
		}
	}()
	line, err := bufio.NewReader(output).ReadString('\n')
	endpoint, ok := strings.CutPrefix(strings.TrimSpace(line), "Serving shop at ")
	if err != nil || !ok {
		t.Fatal(line, err)
	}
	client := http.Client{Timeout: 5 * time.Second}
	res, err := client.Post(endpoint+"/pay?ref=43", "text/plain", strings.NewReader("item"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 202 {
		t.Fatal(res.StatusCode)
	}
	select {
	case got := <-events:
		if got != "POST /event/43 item" {
			t.Fatal(got)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("callback missing")
	}
	res, err = client.Get(endpoint + "/other")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 429 || res.Header.Get("Retry-After") == "" {
		t.Fatal(res.StatusCode, res.Header)
	}
}
