package rest

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

type sharedBindingTestStore struct {
	*bindingTestStore
	shared models.CSVSourceData
}

func (s *sharedBindingTestStore) SharedCSVContents(_ context.Context, recipient, owner int, name string) (models.CSVSourceData, error) {
	if recipient != 2 || owner != 1 || name != "catalog" {
		return models.CSVSourceData{}, sql.ErrNoRows
	}
	return s.shared, nil
}

func TestLocalAndSharedCSVBindingsUseDistinctSnapshots(t *testing.T) {
	makeStub := func(id, owner int, where string) models.RestStub {
		priority := int32(id)
		return models.RestStub{ID: id, Name: "catalog", Method: "GET", Path: "/stock", Type: "template", Priority: &priority, ResponseBody: "{{data.items.0.label}}",
			RequestConditions: &models.RequestConditions{DataSource: &models.CSVBinding{Name: "catalog", SourceProjectID: owner, Where: where}}}
	}
	local := makeStub(2, 0, "")
	foreign := makeStub(1, 1, "label = '{{request.query.label}}'")
	store := &sharedBindingTestStore{bindingTestStore: &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{foreign, local}}, data: "label\nlocal"},
		shared: models.CSVSourceData{Contents: "label\nshared"}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ label, want string }{{"shared", "shared"}, {"other", "local"}} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/2/stock?label="+tc.label, nil))
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
