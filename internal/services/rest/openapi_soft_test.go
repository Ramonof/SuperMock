package rest

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestSoftValidationKeepsStubAndBothWarnings(t *testing.T) {
	store := &widgetStore{doc: strings.Replace(widgetContract, "'201': {description: Created}", "'202': {description: Accepted}", 1), revision: 1, mode: "soft", validateResponses: true}
	store.stubs = []models.RestStub{{ID: 3, Method: "POST", Path: "/widgets/{id}", Type: "template", ResponseStatus: 201, ResponseBody: "{{{request.body}}}", ResponseHeaders: `{"X-Result":"intact"}`, ChunkedDelay: &models.ChunkedDelay{NumberOfChunks: 2, TotalDuration: 1}}}
	service := New(nil, store, store, store, store)
	r := httptest.NewRequest("POST", "/projects/1/widgets/42?limit=2", strings.NewReader(`{"name":false}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Client", "client")
	w := httptest.NewRecorder()
	service.ServeStub(w, r)
	if w.Code != 201 || w.Body.String() != `{"name":false}` || w.Header().Get("X-Result") != "intact" || !w.Flushed {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	if len(store.logs) != 1 {
		t.Fatal(store.logs)
	}
	entry := store.logs[0]
	if !entry.Matched || entry.Status != 201 || len(entry.ValidationIssues) != 2 || entry.ValidationIssues[0].Field != "/name" || entry.ValidationIssues[1].Within != "status" {
		t.Fatal(entry)
	}

	w = httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/missing", nil))
	entry = store.logs[1]
	if w.Code != 404 || entry.Matched || len(entry.ValidationIssues) != 1 || entry.ValidationIssues[0].Within != "path" {
		t.Fatal(w.Code, entry)
	}
}

func TestSoftValidationPreservesOverLimitBody(t *testing.T) {
	store := &widgetStore{doc: widgetContract, revision: 1, mode: "soft"}
	store.stubs = []models.RestStub{{ID: 1, Path: "/widgets/{id}", Method: "POST", Type: "text", ResponseBody: "ok", ResponseStatus: 202}}
	data := strings.Repeat("a", (1<<20)+65536)
	r := httptest.NewRequest("POST", "/projects/1/widgets/1?limit=1", strings.NewReader(data))
	service := New(nil, store, store, store, store)
	w := httptest.NewRecorder()
	service.ServeStub(w, r)
	got, err := io.ReadAll(r.Body)
	entry := store.logs[0]
	if err != nil || string(got) != data || w.Code != 202 || len(entry.ValidationIssues) != 1 || entry.ValidationIssues[0].Rule != "size" {
		t.Fatal(err, len(got), w.Code, entry)
	}
}
