package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type previewStore struct {
	*testStore
	project, owner int
	name           string
	selection      dbsource.Selection
	table          models.CSVTable
	err            error
}

func (s *previewStore) SelectDatabaseRows(_ context.Context, project, owner int, name string, build dbsource.BuildSelection) (models.CSVTable, error) {
	s.project, s.owner, s.name, s.selection = project, owner, name, build("postgresql", "stock")
	return s.table, s.err
}

func TestDatabasePreview(t *testing.T) {
	store := &previewStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	request := mux.SetURLVars(httptest.NewRequest("GET", "/?limit=999", nil), map[string]string{"project_id": "7", "name": "inventory"})
	read := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.PreviewDatabaseSource(w, request)
		return w
	}
	if w := read(); w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("empty table: %d %s", w.Code, w.Body)
	}
	if err := store.table.AppendJSONRow([]byte(`{"id":9007199254740993,"note":null}`)); err != nil {
		t.Fatal(err)
	}
	w := read()
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || store.project != 7 || store.owner != 7 || store.name != "inventory" || store.selection.Clause != " LIMIT 10" || len(store.selection.Args) != 0 {
		t.Fatalf("preview status %d, headers %v, selection %+v", w.Code, w.Header(), store.selection)
	}
	var rows []map[string]json.RawMessage
	if err := json.Unmarshal(w.Body.Bytes(), &rows); err != nil || len(rows) != 1 || string(rows[0]["id"]) != "9007199254740993" || string(rows[0]["note"]) != "null" {
		t.Fatalf("preview payload: %s", w.Body)
	}
	store.err = sql.ErrNoRows
	if w := read(); w.Code != 404 {
		t.Fatalf("missing source: %d", w.Code)
	}
	store.err = errors.New("private driver detail")
	if w := read(); w.Code != 502 || strings.Contains(w.Body.String(), store.err.Error()) {
		t.Fatalf("driver error: %d %s", w.Code, w.Body)
	}
}

func TestSharedDatabasePreview(t *testing.T) {
	store := &previewStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	read := func(owner string) *httptest.ResponseRecorder {
		request := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": "7", "owner_id": owner, "name": "stock"})
		w := httptest.NewRecorder()
		service.PreviewDatabaseSource(w, request)
		return w
	}
	for _, owner := range []string{"", "0", "-1", "invalid", "7"} {
		if w := read(owner); w.Code != 400 || store.project != 0 {
			t.Fatalf("invalid owner %q: %d, store called for %d", owner, w.Code, store.project)
		}
	}
	if w := read("9"); w.Code != 200 || store.project != 7 || store.owner != 9 || store.name != "stock" || store.selection.Clause != " LIMIT 10" {
		t.Fatalf("shared preview: %d, recipient %d, owner %d, selection %+v", w.Code, store.project, store.owner, store.selection)
	}
	store.err = sql.ErrNoRows
	if w := read("9"); w.Code != 404 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing grant: %d, headers %v", w.Code, w.Header())
	}
}
