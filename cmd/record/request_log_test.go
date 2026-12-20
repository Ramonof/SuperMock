package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRequestLogFlags(t *testing.T) {
	if defaultRequestLog(io.Discard) != "off" {
		t.Fatal("unexpected unattended logs")
	}
	for _, tc := range []struct{ flag, level string }{{"-v", "full"}, {"-q", "off"}, {"--request-log-level=summary", "summary"}, {"", ""}} {
		args := []string{"record", "https://example.org", "--out", "data"}
		if tc.flag != "" {
			args = append(args, tc.flag)
		}
		o, err := parseOptions(args, io.Discard)
		if err != nil || o.requestLog.level != tc.level {
			t.Fatal(tc, o.requestLog.level, err)
		}
	}
	t.Setenv("WMC_RUN_REQUEST_LOG_LEVEL", "full")
	cfg, err := playbackFlags(nil, io.Discard, true)
	if err != nil || cfg.requestLogLevel != "full" {
		t.Fatal(cfg, err)
	}
	t.Setenv("WMC_RUN_REQUEST_LOG_LEVEL", "invalid")
	cfg, err = parsePlayback([]string{"-q"}, io.Discard)
	if err != nil || cfg.requestLogLevel != "off" {
		t.Fatal(cfg, err)
	}
	for _, args := range [][]string{nil, {"-v", "-q"}, {"-q=false"}, {"--request-log-level="}, {"--request-log-level=debug"}} {
		if _, err := parsePlayback(args, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
	file := writeManifest(t, "services:\n  a: {out: a, target: 'https://example.org'}\n  b: {out: b, target: 'https://example.org'}\n")
	t.Setenv("WMC_RECORD_MANY_REQUEST_LOG_LEVEL", "summary")
	args := []string{"record-many", "--config", file}
	opts, err := parseServices(args, io.Discard)
	if err != nil || len(opts) != 2 || opts[0].requestLog.level != "summary" || opts[1].requestLog.level != "summary" {
		t.Fatal(opts, err)
	}
	opts, err = parseServices(append(args, "-v"), io.Discard)
	if err != nil || opts[0].requestLog.level != "full" {
		t.Fatal(opts, err)
	}
}

func TestRequestLogDetails(t *testing.T) {
	const body = `{"items":[{"id":9876543210987654321,"access_token":"hidden","password":"hidden"}]}`
	for _, level := range []string{"", "off", "summary", "full"} {
		var logs bytes.Buffer
		o := options{name: "orders", requestLog: requestLog{level, log.New(&logs, "", 0)}}
		req := httptest.NewRequest("POST", "/cart/a%2Fb?api-key=hidden&sort=desc", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/problem+json; charset=utf-8")
		req.Header.Set("Authorization", "Bearer hidden")
		req.Header.Set("Cookie", "id=hidden")
		req.Header.Set("X-Client", "hidden")
		w := httptest.NewRecorder()
		o.loggedHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			data, err := io.ReadAll(r.Body)
			if err != nil || string(data) != body || r.Header.Get("Authorization") != "Bearer hidden" {
				t.Fatal(err, string(data))
			}
			w.Header().Set("Set-Cookie", "id=hidden")
			w.Header().Set("Location", "/callback?code=hidden")
			w.Header().Set("Content-Type", "application/x-www-form-urlencoded")
			w.WriteHeader(202)
			io.WriteString(w, "ok=yes&clientSecret=hidden")
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Fatal(err)
			}
		})).ServeHTTP(w, req)
		if !w.Flushed || w.Code != 202 || w.Body.String() != "ok=yes&clientSecret=hidden" {
			t.Fatal(w)
		}
		line := logs.String()
		if level == "" || level == "off" {
			if line != "" {
				t.Fatal(line)
			}
			continue
		}
		if !json.Valid(logs.Bytes()) || strings.Contains(line, "hidden") || !strings.Contains(line, `"status":202`) || !strings.Contains(line, "/cart/a%2Fb") || !strings.Contains(line, `"response_bytes":26`) {
			t.Fatal(line)
		}
		for _, detail := range []string{"9876543210987654321", "desc", "yes", redacted, "request_headers", "response_headers"} {
			if strings.Contains(line, detail) != (level == "full") {
				t.Fatal(level, detail, line)
			}
		}
	}
}

func TestRequestLogBodyOmission(t *testing.T) {
	for _, tc := range []struct{ media, encoding, body string }{
		{"application/json", "", "{\"x\":\"hidden\"} trailing"},
		{"application/json", "gzip", `{"x":"hidden"}`},
		{"application/octet-stream", "", "hidden"},
		{"application/x-www-form-urlencoded", "", "x=hidden%ZZ"},
		{"application/json", "", `{"x":"hidden"}` + strings.Repeat(" ", logBodyLimit)},
	} {
		var b logBody
		io.WriteString(&b, tc.body)
		if b.value(http.Header{"Content-Type": {tc.media}, "Content-Encoding": {tc.encoding}}) != omitted || len(b.data) > logBodyLimit {
			t.Fatal(tc.media)
		}
	}
}

func startLoggedService(t *testing.T, services []options, prefix string) (string, runnerLines) {
	t.Helper()
	out, logs := make(runnerLines, 10), make(runnerLines, 10)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	done := make(chan error, 1)
	go func() { done <- run(ctx, services, out, logs); close(out) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return out.addr(t, prefix), logs
}

func requestLogLine(t *testing.T, logs runnerLines) string {
	t.Helper()
	select {
	case line := <-logs:
		if !json.Valid([]byte(line)) {
			t.Fatal(line)
		}
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no request log")
	}
	return ""
}

func TestRequestLogRecorderAndPlayback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"recorded":true}`)
	}))
	defer server.Close()
	opts, err := parseServices([]string{"record", server.URL, "--out", t.TempDir(), "-p", "random", "-v"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	base, logs := startLoggedService(t, opts, "Recording")
	playbackRequest(t, "GET", base+"/one", "", 200)
	if line := requestLogLine(t, logs); !strings.Contains(line, `"recorded":true`) {
		t.Fatal(line)
	}
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {path: orders, port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir, "--request-log-level=summary"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := preparePlayback(cfg, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	base, logs = startLoggedService(t, plan.services, "Serving orders")
	playbackRequest(t, "GET", base+"/orders/a%2Fb?q=x", "", 201)
	if line := requestLogLine(t, logs); !strings.Contains(line, `"status":201`) || strings.Contains(line, "query") {
		t.Fatal(line)
	}
}

func TestRequestLogPartialReadAndFlush(t *testing.T) {
	var logs bytes.Buffer
	o := options{requestLog: requestLog{"full", log.New(&logs, "", 0)}}
	r := httptest.NewRequest("POST", "/", strings.NewReader("x=hidden&other=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	o.loggedHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadFull(r.Body, make([]byte, 8)); err != nil {
			t.Fatal(err)
		}
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatal(err)
		}
		w.WriteHeader(500)
	})).ServeHTTP(w, r)
	if !strings.Contains(logs.String(), `"status":200`) || strings.Contains(logs.String(), "hidden") || !strings.Contains(logs.String(), omitted) {
		t.Fatal(logs.String())
	}
	rest, _ := io.ReadAll(r.Body)
	if string(rest) != "&other=1" {
		t.Fatal(string(rest))
	}
}

func TestRequestLogInterruptedResponse(t *testing.T) {
	for _, level := range []string{"off", "summary", "full"} {
		for _, partial := range []bool{true, false} {
			var logs bytes.Buffer
			opts := options{name: "shop", requestLog: requestLog{level: level, output: log.New(&logs, "", 0)}}
			req := httptest.NewRequest("POST", "/reset", strings.NewReader("private"))
			req.Header.Set("Authorization", "Bearer private")
			handler := opts.loggedHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if partial {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(202)
					_, _ = io.WriteString(w, `"private"`)
				}
				panic(http.ErrAbortHandler)
			}))
			func() {
				defer func() {
					if recover() != http.ErrAbortHandler {
						t.Fatal("lost stream reset")
					}
				}()
				handler.ServeHTTP(httptest.NewRecorder(), req)
			}()
			if level == "off" {
				if logs.Len() != 0 {
					t.Fatal(logs.String())
				}
				continue
			}
			var record struct {
				Aborted bool
				Status  int
				Bytes   int `json:"response_bytes"`
			}
			if err := json.Unmarshal(logs.Bytes(), &record); err != nil || !record.Aborted || strings.Contains(logs.String(), "private") || strings.Contains(logs.String(), "response_body") {
				t.Fatal(logs.String(), err)
			}
			if partial && (record.Status != 202 || record.Bytes != 9) || !partial && (record.Status != 0 || record.Bytes != 0) {
				t.Fatal(record)
			}
		}
	}
}
