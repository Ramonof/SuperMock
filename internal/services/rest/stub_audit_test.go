package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type auditTestStore struct {
	testStore
	project, limit   int
	before           int64
	includeResources bool
}

func (s *auditTestStore) ProjectAuditEvents(_ context.Context, p int, b int64, l int, includeResources bool) ([]models.ProjectAuditEvent, error) {
	s.project, s.before, s.limit, s.includeResources = p, b, l, includeResources
	return []models.ProjectAuditEvent{{ID: 9007199254740993}, {ID: 5}}, nil
}
func TestStubAuditHandler(t *testing.T) {
	store := new(auditTestStore)
	s := New(nil, store, store, store, store)
	call := func(project, query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.GetStubAuditEvents(w, mux.SetURLVars(httptest.NewRequest("GET", "/audit-events"+query, nil), map[string]string{"project_id": project}))
		return w
	}
	w := call("4", "?limit=1&before=9007199254740995")
	if w.Code != 200 || store.project != 4 || store.limit != 2 || store.before != 9007199254740995 || !strings.Contains(w.Body.String(), `"next_before":"9007199254740993"`) || strings.Contains(w.Body.String(), `"id":"5"`) {
		t.Fatal(w.Code, w.Body)
	}
	w = call("4", "?scope=project")
	if w.Code != 200 || !store.includeResources {
		t.Fatal(w.Code)
	}
	w = call("4", "")
	if w.Code != 200 || store.limit != 51 || store.includeResources || strings.Contains(w.Body.String(), "next_before") {
		t.Fatal(w.Code, w.Body)
	}
	for _, q := range []string{"?scope=other", "?limit=0", "?limit=201", "?before=", "?before=-1", "?before=bad", "?format=csv", "?format=ndjson&before=1", "?format=ndjson&limit=10"} {
		if w := call("4", q); w.Code != 400 {
			t.Fatal(q, w.Code)
		}
	}
	if w := call("zero", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
}

type exportTestStore struct {
	auditTestStore
	events []audit.ExportEvent
	err    error
}

func (s *exportTestStore) ExportProjectAudit(_ context.Context, project int, all bool, visit func(audit.ExportEvent) error) error {
	s.project, s.includeResources = project, all
	for _, e := range s.events {
		if err := visit(e); err != nil {
			return err
		}
	}
	return s.err
}

func TestAuditDownload(t *testing.T) {
	store := new(exportTestStore)
	s := New(nil, store, store, store, store)
	call := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest("GET", "/audit-events?scope=project&format=ndjson", nil), map[string]string{"project_id": "4"})
		s.GetStubAuditEvents(w, r)
		return w
	}
	w := call()
	if w.Code != 200 || w.Body.Len() != 0 || w.Header().Get("Content-Disposition") != `attachment; filename="project-4-audit.ndjson"` || w.Header().Get("Content-Type") != "application/x-ndjson" || !store.includeResources || store.project != 4 {
		t.Fatal(w)
	}
	store.err = errors.New("storage error")
	if w = call(); w.Code != 500 || w.Header().Get("Content-Disposition") != "" {
		t.Fatal(w)
	}
	store.events = []audit.ExportEvent{{Action: "CREATE"}, {Action: "DELETE"}}
	store.err = nil
	w = call()
	if w.Code != 200 || strings.Count(w.Body.String(), "\n") != 2 || !strings.Contains(w.Body.String(), `"action":"DELETE"`) {
		t.Fatal(w)
	}
	store.err = errors.New("interrupted")
	defer func() {
		if recovered := recover(); recovered != http.ErrAbortHandler {
			t.Fatalf("expected interrupted transfer, got %v", recovered)
		}
	}()
	call()
}
