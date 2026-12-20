package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Never use a collector configured on the developer's machine.
func resetRunnerTelemetry(t *testing.T) {
	t.Helper()
	for _, key := range []string{"OTEL_SDK_DISABLED", "OTEL_RESOURCE_ATTRIBUTES", "OTEL_SERVICE_NAME", "OTEL_TRACES_SAMPLER_ARG", "OTEL_METRIC_EXPORT_INTERVAL", "OTEL_PROPAGATORS"} {
		t.Setenv(key, "")
	}
	t.Setenv("OTEL_TRACES_SAMPLER", "parentbased_always_on")
	for _, signal := range []string{"TRACES", "METRICS", "LOGS", ""} {
		if signal != "" {
			t.Setenv("OTEL_"+signal+"_EXPORTER", "none")
			signal += "_"
		}
		for _, key := range []string{"ENDPOINT", "PROTOCOL", "HEADERS", "INSECURE", "COMPRESSION", "CERTIFICATE", "CLIENT_CERTIFICATE", "CLIENT_KEY", "TIMEOUT"} {
			t.Setenv("OTEL_EXPORTER_OTLP_"+signal+key, "")
		}
	}
}

type telemetryOutput struct {
	bytes.Buffer
	addresses chan string
}

func (w *telemetryOutput) Write(data []byte) (int, error) {
	n, err := w.Buffer.Write(data)
	if _, addr, ok := strings.Cut(string(data), " at "); ok && bytes.HasPrefix(data, []byte("Serving ")) {
		w.addresses <- strings.TrimSpace(addr)
	}
	return n, err
}

func runTelemetryFixture(t *testing.T, dir string, serve bool, n int, send func([]string)) string {
	t.Helper()
	out := &telemetryOutput{addresses: make(chan string, n)}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runPlaybackMode(ctx, []string{"--wiremock-dir", dir, "--admin-port=-1", "--request-log-level=off"}, out, io.Discard, serve)
	}()
	var urls []string
	for range n {
		select {
		case addr := <-out.addresses:
			urls = append(urls, addr)
		case err := <-done:
			t.Fatal("failed before ready", err)
		case <-ctx.Done():
			t.Fatal("timeout waiting for runner")
		}
	}
	send(urls)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown timed out")
	}
	return out.String()
}

func TestRunnerTelemetryConsole(t *testing.T) {
	for _, serve := range []bool{false, true} {
		t.Run(fmt.Sprintf("serve=%t", serve), func(t *testing.T) {
			resetRunnerTelemetry(t)
			for _, s := range []string{"TRACES", "METRICS", "LOGS"} {
				t.Setenv("OTEL_"+s+"_EXPORTER", "console")
			}
			t.Setenv("OTEL_SERVICE_NAME", "ci-fixture")
			dir := t.TempDir()
			writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
			writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
			out := runTelemetryFixture(t, dir, serve, 2, func(urls []string) {
				req, _ := http.NewRequest("POST", urls[0]+"/private-path?token=secret-query", strings.NewReader("private-body"))
				req.Header.Set("Authorization", "Bearer secret-header")
				req.Header.Set("Traceparent", "00-11223344556677889900112233445566-1122334455667788-01")
				res, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				res.Body.Close()
				if res.StatusCode != 404 {
					t.Fatal(res.Status)
				}
				playbackRequest(t, "POST", urls[1]+"/v1/serve/reload", "", 200)
				playbackRequest(t, "GET", urls[0]+"/orders/a%2Fb?q=x", "", 201)
			})
			for _, key := range []string{"ci-fixture", "11223344556677889900112233445566", "http.server.request.duration", "http.response.status_code", "supermock.service", "HTTP request completed", "404", "201"} {
				if !strings.Contains(out, key) {
					t.Errorf("missing %q, output length %d", key, len(out))
				}
			}
			for _, key := range []string{"private-path", "private-body", "secret-header", "secret-query", "/v1/serve/reload"} {
				if strings.Contains(out, key) {
					t.Errorf("unexpected private value %q in telemetry", key)
				}
			}
			if strings.Count(out, "HTTP request completed") != 2 {
				t.Error("unexpected request count")
			}
		})
	}
}

func TestRunnerTelemetryInvalidConfig(t *testing.T) {
	resetRunnerTelemetry(t)
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	t.Setenv("OTEL_TRACES_EXPORTER", "mistyped")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var out bytes.Buffer
	err := runPlayback(ctx, []string{"--wiremock-dir", dir}, &out, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "OTEL_TRACES_EXPORTER") || out.Len() != 0 {
		t.Fatal(out.String(), err)
	}
}

func TestRunnerTelemetryManagedSwitch(t *testing.T) {
	resetRunnerTelemetry(t)
	t.Setenv("OTEL_LOGS_EXPORTER", "console")
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	lines, base, admin := startManagedForTest(t, dir)
	for range 2 {
		playbackRequest(t, "GET", base+"/orders/a%2Fb?q=x", "", 201)
		putMode(t, admin, `{"mode":"serve","config":{"OTEL_LOGS_EXPORTER":"none"}}`, 400)
		putMode(t, admin, `{"mode":"serve"}`, 200)
		select {
		case line := <-lines:
			if !strings.Contains(line, "HTTP request completed") {
				t.Fatal("lost request on mode switch", line)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing final export")
		}
		base = lines.addr(t, "Serving orders")
	}
}
