package rest

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalRecordsTemplateOutcome(t *testing.T) {
	store := &testStore{stubs: []models.RestStub{{ID: 42, Path: "/echo", Method: "POST", Type: "template", ResponseBody: "{{request.body}}", ResponseStatus: 201}}}
	service := newTestService(store)
	for _, tc := range []struct{ size, status int }{{2, 201}, {(1 << 20) + 1, 413}} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("POST", "/projects/2/echo", strings.NewReader(strings.Repeat("a", tc.size))))
		last := store.logs[len(store.logs)-1]
		if w.Code != tc.status || last.Status != w.Code || !last.Matched || last.StubID == nil || *last.StubID != 42 {
			t.Fatal(w.Code, last)
		}
	}
}

func TestJournalStatusMatchesFinalHTTPResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		write  func(*responseStatusWriter)
		status int
	}{
		{"early hints before final", func(w *responseStatusWriter) { w.WriteHeader(103); w.WriteHeader(201); w.WriteHeader(500) }, 201},
		{"write body", func(w *responseStatusWriter) { _, _ = w.Write([]byte("ok")); w.WriteHeader(500) }, 200},
		{"flush", func(w *responseStatusWriter) { _ = http.NewResponseController(w).Flush(); w.WriteHeader(201) }, 200},
		{"no body", func(w *responseStatusWriter) {}, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logged := make(chan int, 1)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				tracked := &responseStatusWriter{ResponseWriter: w}
				tc.write(tracked)
				logged <- tracked.finalStatus()
			}))
			defer srv.Close()
			resp, err := srv.Client().Get(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if got := <-logged; got != resp.StatusCode || got != tc.status {
				t.Fatal(got, resp.StatusCode, tc.status)
			}
		})
	}
}

func TestResetContentSkipsBodyAndPacing(t *testing.T) {
	for _, paced := range []bool{false, true} {
		stub := models.RestStub{ID: 1, Path: "/reset", Method: "GET", Type: "text", ResponseBody: "ignored", ResponseStatus: 205, ResponseHeaders: `{"X-State":"reset"}`}
		if paced {
			stub.ChunkedDelay = &models.ChunkedDelay{NumberOfChunks: 2, TotalDuration: 10}
		}
		store := &testStore{stubs: []models.RestStub{stub}}
		w := httptest.NewRecorder()
		newTestService(store).ServeStub(w, httptest.NewRequest("GET", "/projects/2/reset", nil))
		if w.Code != 205 || w.Body.Len() != 0 || w.Flushed || w.Header().Get("X-State") != "reset" || len(store.logs) != 1 || store.logs[0].Status != 205 {
			t.Errorf("paced %v: %+v, log %v", paced, w, store.logs)
		}
	}
}
