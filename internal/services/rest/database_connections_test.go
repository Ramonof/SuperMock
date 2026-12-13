package rest

import (
	"SuperStub/internal/dbsource"
	"context"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

type connectionTestStore struct {
	*testStore
	inputs  []dbsource.Input
	failure error
}

func (s *connectionTestStore) DatabaseConnections(context.Context) ([]dbsource.Connection, error) {
	return []dbsource.Connection{{ID: "test", Config: s.inputs[0].Config}}, s.failure
}
func (s *connectionTestStore) DeleteDatabaseConnection(context.Context, string) error {
	return s.failure
}
func (s *connectionTestStore) SaveDatabaseConnection(_ context.Context, id string, input dbsource.Input) (dbsource.Connection, error) {
	s.inputs = append(s.inputs, input)
	return dbsource.Connection{ID: id, Config: input.Config}, s.failure
}
func TestConnectionAPIExcludesPasswordsAndValidatesBeforeSaving(t *testing.T) {
	store := &connectionTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	const payload = `{"name":"Inventory","driver":"postgresql","database":"stock","host":"db.example","port":5432,"username":"report","password":"secret-test-value"}`
	call := func(method, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.ManageDatabaseConnections(w, httptest.NewRequest(method, "/", strings.NewReader(body)))
		if strings.Contains(w.Body.String(), "secret-test-value") || strings.Contains(w.Body.String(), `"password"`) {
			t.Fatal("response exposed credential")
		}
		return w
	}
	w := call("POST", payload)
	if w.Code != 201 || len(store.inputs) != 1 || store.inputs[0].SSLMode != "verify-full" {
		t.Fatal(w.Code)
	}
	if call("GET", "").Code != 200 {
		t.Fatal("list failed")
	}
	for _, bad := range []string{payload + "{}", strings.Replace(payload, "db.example", "/socket", 1), strings.Replace(payload, "5432", "0", 1), strings.Replace(payload, "postgresql", "unknown", 1)} {
		if call("POST", bad).Code != 400 {
			t.Fatal("invalid connection accepted")
		}
	}
	if len(store.inputs) != 1 {
		t.Fatal("invalid input reached storage")
	}
	store.failure = dbsource.ErrConnectionName
	if call("POST", payload).Code != 409 {
		t.Fatal("missing conflict response")
	}
	w = httptest.NewRecorder()
	service.ManageDatabaseConnections(w, mux.SetURLVars(httptest.NewRequest("DELETE", "/", nil), map[string]string{"connection_id": "bad"}))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}
