package rest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/audit"
	"github.com/gorilla/mux"
)

type deleteActorStore struct {
	*testStore
	actor string
}

func (s *deleteActorStore) DeleteStub(ctx context.Context, _, _ string) (int64, error) {
	s.actor = audit.Actor(ctx)
	return 1, nil
}

func TestDeleteRestStubPreservesAuthenticatedActor(t *testing.T) {
	store := &deleteActorStore{testStore: &testStore{}}
	req := httptest.NewRequest(http.MethodDelete, "/projects/2/stub/9", nil)
	req = req.WithContext(audit.WithActor(req.Context(), "alice"))
	req = mux.SetURLVars(req, map[string]string{"project_id": "2", "id": "9"})
	w := httptest.NewRecorder()
	New(nil, store, store, store, store).DeleteRestStub(w, req)
	if w.Code != http.StatusNoContent || store.actor != "alice" {
		t.Fatalf("delete returned %d with actor %q", w.Code, store.actor)
	}
}
