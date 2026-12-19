package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunnerFlushLiveRecording(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "recorded") }))
	defer upstream.Close()
	cfg := writeManifest(t, fmt.Sprintf("services:\n  orders: {target: %s, out: captured, port: -1}\n", upstream.URL))
	t.Setenv("WMC_ADMIN_PORT", "-1")
	services, err := parseServices([]string{"record-many", "--config", cfg, "--max-batch-requests=10"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() { err := run(ctx, services, writer, io.Discard); writer.CloseWithError(err); done <- err }()
	defer func() {
		stop()
		reader.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("recorder did not stop")
		}
	}()
	lines := bufio.NewReader(reader)
	urls := map[string]string{}
	for range 2 {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		name, addr, ok := strings.Cut(strings.TrimSpace(line), " at ")
		if !ok {
			t.Fatal(line)
		}
		urls[name] = addr
	}
	flush := urls["Serving Runner admin"] + "/v1/record-many/flush"
	count := func(want int) {
		t.Helper()
		paths, err := filepath.Glob(filepath.Join(filepath.Dir(cfg), "captured", "*.json"))
		if err != nil || len(paths) != want {
			t.Fatal(paths, err)
		}
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(data), "recorded") {
				t.Fatal(err, string(data))
			}
		}
	}
	playbackRequest(t, "GET", urls["Recording orders"]+"/one", "", 200)
	count(0)
	playbackRequest(t, "GET", flush, "", 405)
	count(0)
	playbackRequest(t, "POST", flush, "", 200)
	count(1)
	playbackRequest(t, "POST", flush, "", 200)
	count(1)
	playbackRequest(t, "GET", urls["Recording orders"]+"/two", "", 200)
	playbackRequest(t, "POST", flush, "", 200)
	count(2)
}

func TestRunnerFlushRetryAndIsolation(t *testing.T) {
	admin := new(recordingAdmin)
	var calls [2]int
	for i := range calls {
		b := &recordingBatch{sink: func(context.Context, string, []byte) error {
			calls[i]++
			if i == 0 && calls[i] == 1 {
				return errors.New("private failure")
			}
			return nil
		}}
		if err := b.add(context.Background(), "order", []byte("payload")); err != nil {
			t.Fatal(err)
		}
		admin.register(b)
	}
	for _, tc := range []struct {
		host, origin string
		status       int
		want         [2]int
	}{
		{"nonlocal.example", "", 403, [2]int{}},
		{"localhost", "https://foreign.example", 403, [2]int{}},
		{"localhost", "", 500, [2]int{1, 1}},
		{"127.0.0.1:18080", "http://127.0.0.1:18080", 200, [2]int{2, 1}},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://"+tc.host+"/v1/record-many/flush", nil)
		req.Header.Set("Origin", tc.origin)
		admin.ServeHTTP(w, req)
		if w.Code != tc.status || calls != tc.want || strings.Contains(w.Body.String(), "private") {
			t.Fatal(w.Code, calls, w.Body.String())
		}
	}
}
