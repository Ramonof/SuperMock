package runnerext

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type chunksRecorder struct {
	*httptest.ResponseRecorder
	sizes  []int
	cancel context.CancelFunc
}

func (w *chunksRecorder) Flush() {
	w.sizes = append(w.sizes, w.Body.Len())
	w.ResponseRecorder.Flush()
	if w.cancel != nil && w.Body.Len() > 0 {
		w.cancel()
	}
}

func TestRunnerExtensionsPacing(t *testing.T) {
	reply := response{Status: 200, Body: []byte("abcdefg"), Chunks: &models.ChunkedDelay{NumberOfChunks: 3, TotalDuration: 9}}
	w := &chunksRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", "/", nil)
	reply.writeTo(w, req)
	if !reflect.DeepEqual(w.sizes, []int{0, 2, 4, 7}) || w.Body.String() != "abcdefg" {
		t.Fatal(w.sizes)
	}
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	w = &chunksRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	reply.writeTo(w, req.WithContext(ctx))
	if !reflect.DeepEqual(w.sizes, []int{0, 2}) {
		t.Fatal(w.sizes)
	}
	for _, status := range []int{204, 205, 304} {
		reply.Status = status
		w = &chunksRecorder{ResponseRecorder: httptest.NewRecorder()}
		reply.writeTo(w, req)
		if w.Body.Len() != 0 || len(w.sizes) != 0 {
			t.Fatal(status)
		}
	}
}

func TestRunnerExtensionsHTTP2FaultPreservesConnection(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := response{Status: 200, Body: []byte("ok")}
		if r.URL.Path == "/fault" {
			reply.Fault = models.ConnectionReset
		}
		reply.writeTo(w, r)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	var first net.Conn
	for _, path := range []string{"/fault", "/ok"} {
		var conn net.Conn
		trace := &httptrace.ClientTrace{GotConn: func(info httptrace.GotConnInfo) { conn = info.Conn }}
		req, err := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), trace), "POST", srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := srv.Client().Do(req)
		if path == "/fault" {
			if err == nil {
				resp.Body.Close()
				t.Fatal("expected HTTP/2 stream error")
			}
			first = conn
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if conn == nil || conn != first || err != nil || resp.ProtoMajor != 2 || string(data) != "ok" {
			t.Fatal("affected HTTP/2 connection", err)
		}
	}
}

func TestRunnerExtensionsMultipartLimit(t *testing.T) {
	const media = "Multipart/Form-Data; boundary=test"
	const entry = "--test\r\nContent-Disposition: form-data; name=\"part\"\r\n\r\ntext\r\n"
	good := strings.Repeat(entry, 1000) + "--test--\r\n"
	if !validMultipart(media, []byte(good)) || validMultipart(media, []byte(entry+good)) || validMultipart(media, []byte(entry)) {
		t.Fatal("part count or framing check failed")
	}
	for _, body := range []string{entry, entry + good} {
		req := httptest.NewRequest("POST", "/upload", strings.NewReader(body))
		req.Header.Set("Content-Type", media)
		w := httptest.NewRecorder()
		new(Engine).ServeHTTP(w, req)
		if w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}

func TestRunnerExtensionsDeliveryProtocol(t *testing.T) {
	const replies = `{"status":200,"body":"YWJj","delivery":41,"chunks":{"numberOfChunks":3,"totalDuration":9}}
{"error":"IllegalStateException"}
{"status":201,"delivery":42,"delay":15}
{"status":204}
{"status":202}
`
	in := new(loaderInput)
	e := &Engine{input: in, gate: make(chan struct{}, 1), output: bufio.NewScanner(strings.NewReader(replies))}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &chunksRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	e.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", "/slow", nil))
	if w.Body.String() != "a" || ctx.Err() == nil {
		t.Fatal(w.Body.String(), ctx.Err())
	}
	for _, status := range []int{201, 202} {
		w := httptest.NewRecorder()
		e.ServeHTTP(w, httptest.NewRequest("GET", "/fast", nil))
		if w.Code != status {
			t.Fatalf("got %d, want %d", w.Code, status)
		}
	}
	lines := strings.Split(strings.TrimSpace(in.String()), "\n")
	if len(lines) != 5 {
		t.Fatal(in.String())
	}
	for i, id := range []uint64{41, 42} {
		var receipt [2]uint64
		line := lines[2*i+1]
		if !strings.HasPrefix(line, "C") || json.Unmarshal([]byte(line[1:]), &receipt) != nil || receipt[0] != id {
			t.Fatalf("unexpected delivery receipt %q", line)
		}
	}
}
