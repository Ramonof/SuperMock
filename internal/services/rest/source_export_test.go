package rest

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type sourceExportTestStore struct {
	*accessTestStore
	table models.CSVTable
	err   error
	reads int
}

func (s *sourceExportTestStore) SelectDatabaseRows(ctx context.Context, recipient, owner int, name string, build dbsource.BuildSelection) (models.CSVTable, error) {
	id, ok := models.SourceScope(ctx)
	if !ok || id != 7 || recipient != 3 || owner != 3 || name != "stock" {
		return models.CSVTable{}, errors.New("wrong scope")
	}
	for driver, want := range map[string]string{"postgresql": " LIMIT 10001", "mysql": " LIMIT 10001", "oracle": " FETCH FIRST 10001 ROWS ONLY", "sqlserver": " ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 10001 ROWS ONLY"} {
		if build(driver, "stock").Clause != want {
			return models.CSVTable{}, errors.New("wrong selection")
		}
	}
	s.reads++
	return s.table, s.err
}

func TestDatabaseCSVExport(t *testing.T) {
	store := &sourceExportTestStore{accessTestStore: &accessTestStore{testStore: &testStore{}}}
	service := New(nil, store, store, store, store)
	call := func(role string, want int) string {
		t.Helper()
		store.role = role
		w := httptest.NewRecorder()
		req := mux.SetURLVars(httptest.NewRequest("GET", "/data-sources/7/data", nil), map[string]string{"source_id": "7", "action": "data"})
		service.accessAs(w, req, utils.Principal{UserID: 8, Role: "user"})
		if w.Code != want || want == 200 && w.Header().Get("Content-Type") != "text/csv; charset=utf-8" {
			t.Fatal(w.Code, w.Header())
		}
		return w.Body.String()
	}
	call("", 404)
	call("editor", 403)
	call("viewer", 403)
	if store.reads != 0 {
		t.Fatal("unauthorized read")
	}
	if got := call("admin", 200); got != "" {
		t.Fatal(got)
	}
	for i := 0; i < 11; i++ {
		if err := store.table.AppendJSONRow([]byte(`{"sku":"x,\ny","qty":9007199254740993,"comment":null}`)); err != nil {
			t.Fatal(err)
		}
	}
	if got := call("admin", 200); got != "comment,qty,sku\n"+strings.Repeat(",9007199254740993,\"x,\ny\"\n", 11) {
		t.Fatal(got)
	}
	store.table = models.CSVTable{Columns: []string{"value"}, Rows: [][]string{{""}, {"second"}}}
	if got := call("admin", 200); got != "value\n\"\"\nsecond\n" {
		t.Fatal(got)
	}
	store.table.Rows[0][0] = strings.Repeat("\"", models.MaxCSVBytes/2)
	call("admin", 422)
	store.err = errors.New("private connection details")
	if strings.Contains(call("admin", 502), "private") {
		t.Fatal("database error leaked")
	}
}
