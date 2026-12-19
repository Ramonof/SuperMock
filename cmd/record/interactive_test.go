package main

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInteractiveServiceChosenAfterRecording(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("reply")) }))
	defer upstream.Close()
	for _, create := range []bool{true, false} {
		dir := t.TempDir()
		config := filepath.Join(dir, "wiremock.yaml")
		if !create {
			if err := os.WriteFile(config, []byte("services:\n  aa: {type: grpc}\n  orders: {path: data}\n  zoo: {}\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		o, err := parseOptions([]string{upstream.URL, "--to=local", "--wiremock-dir", dir, "--port=0"}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		input, keys := io.Pipe()
		ready, output := io.Pipe()
		var prompt bytes.Buffer
		done := make(chan error, 1)
		go func() {
			err := runInteractive(ctx, o, input, output, &prompt)
			output.CloseWithError(err)
			done <- err
		}()
		line, err := bufio.NewReader(ready).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		addr := strings.TrimPrefix(strings.TrimSpace(line), "Recording at ")
		for _, path := range []string{"/first", "/second"} {
			resp, err := http.Get(addr + path)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != 200 || resp.Header.Get("X-SuperMock-Recording") != "accepted" {
				t.Fatal(resp.StatusCode, resp.Header)
			}
		}
		if _, err = os.Stat(filepath.Join(dir, "data")); !os.IsNotExist(err) {
			t.Fatal("published before stop")
		}
		if create {
			if _, err = os.Stat(config); !os.IsNotExist(err) {
				t.Fatal("created config before selection")
			}
			io.WriteString(keys, "\n0\n../invalid\n0\norders\n")
		} else {
			cancel() // An interrupt stops recording without consuming the first menu choice.
			io.WriteString(keys, "1\n")
		}
		keys.Close()
		select {
		case err = <-done:
			if err != nil {
				t.Fatal(err, prompt.String())
			}
		case <-time.After(8 * time.Second):
			t.Fatal("interactive recorder did not drain")
		}
		cancel()
		ready.Close()
		input.Close()
		manifest, err := loadRecorderManifest(config, "")
		if err != nil {
			t.Fatal(err)
		}
		service := manifest.Services["orders"]
		if create && (service.Port < 8001 || service.Path != "orders") {
			t.Fatal(service)
		}
		if !create && (service.Path != "data" || strings.Contains(prompt.String(), `"aa"`) || manifest.Services["zoo"].Path != "") {
			t.Fatal(prompt.String(), manifest)
		}
		expectBundleSize(t, filepath.Join(dir, service.Path), 2)
	}
}

func TestInteractiveCancelAndBufferLimit(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, dir)
	}
	lines := make(chan string, 1)
	lines <- "q"
	close(lines)
	config := filepath.Join(dir, "wiremock.yaml")
	r := interactiveRecording{config: config, lines: lines, prompt: io.Discard}
	b := recordingBatch{bufferLimit: 20, sink: r.save, bundle: true}
	ctx := context.Background()
	data := []byte(`{"name":"one"}`)
	if err := b.add(ctx, "one", data); err != nil {
		t.Fatal(err)
	}
	if err := b.add(ctx, "two", data); err == nil {
		t.Fatal("exceeded memory limit")
	}
	err := b.flush(ctx)
	files, _ := filepath.Glob(filepath.Join(dir, "supermock-pending-*", "*.json"))
	if err == nil || len(files) != 1 || !strings.Contains(err.Error(), filepath.Dir(files[0])) {
		t.Fatal(files, err)
	}
	if got, err := os.ReadFile(files[0]); err != nil || !bytes.Equal(data, got) {
		t.Fatal("bad recovery", err)
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatal("created manifest on cancellation")
	}
	for _, flag := range []string{"--max-batch-requests=2", "--max-batch-bytes=4096", "--api=http://localhost"} {
		if _, err := parseOptions([]string{"https://example.org", "--to=local", flag}, io.Discard); err == nil {
			t.Fatal(flag)
		}
	}
}
