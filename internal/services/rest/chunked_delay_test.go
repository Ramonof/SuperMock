package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

type chunkRecorder struct {
	*httptest.ResponseRecorder
	sizes  []int
	cancel context.CancelFunc
}

func (w *chunkRecorder) Flush() {
	w.sizes = append(w.sizes, w.Body.Len())
	w.ResponseRecorder.Flush()
	if w.cancel != nil && w.Body.Len() > 0 {
		w.cancel()
	}
}

func TestPacedResponseFlushAndCancellation(t *testing.T) {
	d := &models.ChunkedDelay{NumberOfChunks: 3, TotalDuration: 12}
	stub := models.RestStub{ID: 2, Method: "ANY", Path: "/paced", Name: "sample", Type: "base64", ResponseBody: "AAECAwQFBg==", ChunkedDelay: d}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	w := &chunkRecorder{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()
	s.ServeStub(w, httptest.NewRequest("GET", "/projects/1/paced", nil))
	if !reflect.DeepEqual(w.sizes, []int{0, 2, 4, 7}) || !reflect.DeepEqual(w.Body.Bytes(), []byte{0, 1, 2, 3, 4, 5, 6}) || time.Since(start) < 12*time.Millisecond {
		t.Fatal(w.sizes, w.Body.Bytes(), time.Since(start))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w = &chunkRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
	s.ServeStub(w, httptest.NewRequest("GET", "/projects/1/paced", nil).WithContext(ctx))
	if !reflect.DeepEqual(w.sizes, []int{0, 2}) {
		t.Fatal(w.sizes)
	}
	w = &chunkRecorder{ResponseRecorder: httptest.NewRecorder()}
	s.ServeStub(w, httptest.NewRequest("HEAD", "/projects/1/paced", nil))
	if w.Body.Len() != 0 || len(w.sizes) != 0 || w.Header().Get("Content-Length") != "7" {
		t.Fatal(w.sizes, w.Header())
	}
}

// Block the writer after the first body flush. The client must already be
// able to read that first byte before letting the server send the rest.
type gatedFlush struct {
	http.ResponseWriter
	flushes int
	ack     <-chan struct{}
}

func (w *gatedFlush) Flush() {
	w.ResponseWriter.(http.Flusher).Flush()
	w.flushes++
	if w.flushes == 2 {
		<-w.ack
	}
}

func TestPacedTemplateStreamsOverHTTP(t *testing.T) {
	stub := models.RestStub{ID: 3, Method: "GET", Path: "/data", Type: "template", ResponseBody: "{{request.method}}", ChunkedDelay: &models.ChunkedDelay{NumberOfChunks: 10, TotalDuration: 9}}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	ack := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.ServeStub(&gatedFlush{ResponseWriter: w, ack: ack}, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL+"/projects/1/data", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		close(ack)
		t.Fatal(err)
	}
	defer resp.Body.Close()
	first := make([]byte, 1)
	_, err = io.ReadFull(resp.Body, first)
	close(ack)
	if err != nil || string(first) != "G" {
		t.Fatal(string(first), err)
	}
	rest, err := io.ReadAll(resp.Body)
	if err != nil || string(rest) != "ET" {
		t.Fatal(string(rest), err)
	}
}

func TestChunkedDelayRoundTripsAndStepOverrides(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPath":"/slow"},"response":{"body":"hello","fixedDelayMilliseconds":10,"chunkedDribbleDelay":{"numberOfChunks":3,"totalDuration":45}}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(4)
	if err != nil {
		t.Fatal(err)
	}
	var v openAPIVariant
	data, err := json.Marshal(variantFromStub(stub))
	if err != nil || json.Unmarshal(data, &v) != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(v.stub(4, "/slow", "GET"))
	if err != nil || !reflect.DeepEqual(out.Response.ChunkedDelay, m.Response.ChunkedDelay) || out.Response.Delay != 10 {
		t.Fatal(out, err)
	}
	steps, err := models.ParseResponseSteps(`[{},{ "chunked_delay":null},{"chunked_delay":{"numberOfChunks":1,"totalDuration":5}}]`)
	if err != nil || steps[0].Apply(stub).ChunkedDelay != stub.ChunkedDelay || steps[1].Apply(stub).ChunkedDelay != nil || steps[2].Apply(stub).ChunkedDelay.NumberOfChunks != 1 {
		t.Fatal(steps, err)
	}
	for _, raw := range []string{`{}`, `{"numberOfChunks":0,"totalDuration":2}`, `{"numberOfChunks":10001,"totalDuration":1}`, `{"numberOfChunks":1,"totalDuration":60001}`, `{"numberOfChunks":2,"totalDuration":5,"unknown":1}`} {
		var d models.ChunkedDelay
		if json.Unmarshal([]byte(raw), &d) == nil {
			t.Fatal(raw)
		}
	}
}
