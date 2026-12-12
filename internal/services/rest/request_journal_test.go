package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestJournalRejectsInvalidFilters(t *testing.T) {
	service := newTestService(&testStore{})
	for _, query := range []string{
		"limit=0", "limit=501", "status=99", "status=600", "status=two",
		"matched=no", "matched=true&matched=false", "method=", "path=relative",
		"view=approximate", "path=%xx", "unknown=1",
	} {
		t.Run(query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/stub-requests?"+query, nil)
			rec := httptest.NewRecorder()
			service.GetRestRequestLogs(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, body %q", rec.Code, rec.Body.String())
			}
		})
	}
}

type deleteJournalStore struct {
	*testStore
	project int
	id      int64
	deleted bool
	err     error
}

func (s *deleteJournalStore) DeleteRestRequest(_ context.Context, project int, id int64) (bool, error) {
	s.project, s.id = project, id
	return s.deleted, s.err
}

func TestDeleteJournalEntry(t *testing.T) {
	for _, tc := range []struct {
		project, id, query, method string
		deleted                    bool
		err                        error
		status                     int
	}{
		{"7", "9007199254740993", "", "DELETE", true, nil, 204},
		{"7", "9007199254740993", "", "DELETE", false, nil, 404},
		{"7", "9007199254740993", "", "DELETE", false, errors.New("db"), 500},
		{"x", "1", "", "DELETE", false, nil, 400},
		{"7", "0", "", "DELETE", false, nil, 400},
		{"7", "9223372036854775808", "", "DELETE", false, nil, 400},
		{"7", "2", "?matched=true", "DELETE", false, nil, 400},
		{"7", "2", "", "OPTIONS", false, nil, 204},
	} {
		store := &deleteJournalStore{testStore: &testStore{}, deleted: tc.deleted, err: tc.err}
		req := mux.SetURLVars(httptest.NewRequest(tc.method, "/entry"+tc.query, nil), map[string]string{"project_id": tc.project, "request_id": tc.id})
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).DeleteRestRequest(w, req)
		if w.Code != tc.status {
			t.Fatalf("%+v: %d", tc, w.Code)
		}
		if tc.status == 400 || tc.method == "OPTIONS" {
			if store.id != 0 {
				t.Fatal("unexpected delete", tc)
			}
		} else if store.project != 7 || store.id != 9007199254740993 {
			t.Fatal(store.project, store.id)
		}
	}
	b, err := json.Marshal(models.RestRequestLog{ID: 9007199254740993})
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(b, &fields) != nil || string(fields["request_id"]) != `"9007199254740993"` || string(fields["id"]) != "9007199254740993" {
		t.Fatal(string(b), err)
	}
}
