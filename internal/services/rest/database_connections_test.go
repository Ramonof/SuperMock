package rest

import (
	"SuperStub/internal/dbsource"
	"context"
	"database/sql"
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

func (s *connectionTestStore) DatabaseConnection(_ context.Context, id string) (dbsource.Connection, error) {
	return dbsource.Connection{ID: id, Config: s.inputs[0].Config}, s.failure
}
func (s *connectionTestStore) DatabaseConnectionPage(_ context.Context, q string, limit, offset int) ([]dbsource.Connection, int, error) {
	if limit > 0 && (q != "St&ock" || limit != 2 || offset != 2) {
		return nil, 0, sql.ErrNoRows
	}
	return []dbsource.Connection{{ID: "test", Config: s.inputs[0].Config}}, 5, s.failure
}
func (s *connectionTestStore) PatchDatabaseConnection(ctx context.Context, id string, p dbsource.Patch) (dbsource.Connection, error) {
	merged, err := p.Apply(s.inputs[0].Config)
	if err != nil {
		return dbsource.Connection{}, err
	}
	return s.SaveDatabaseConnection(ctx, id, merged)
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

func TestBrowseConnectionsByNameAndID(t *testing.T) {
	store := &connectionTestStore{testStore: &testStore{}, inputs: []dbsource.Input{{Config: dbsource.Config{Name: "Inventory"}, Password: "sensitive"}}}
	service := New(nil, store, store, store, store)
	get := func(path, id string, want int) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		if id != "" {
			req = mux.SetURLVars(req, map[string]string{"connection_id": id})
		}
		w := httptest.NewRecorder()
		service.ManageDatabaseConnections(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "sensitive") {
			t.Fatal(w)
		}
		return w.Body.String()
	}
	id := "bb794157-e588-41ae-972f-cc1fa7fbe7a1"
	if got := get("/database-connections/"+id, id, 200); !strings.Contains(got, id) || !strings.HasPrefix(got, "{") {
		t.Fatal(got)
	}
	got := get("/database-connections?q=St%26ock&page=2&limit=2", "", 200)
	if !strings.Contains(got, `"databaseConnections":[`) || !strings.Contains(got, `"totalPages":3`) || !strings.Contains(got, "page=3") {
		t.Fatal(got)
	}
	get("/database-connections?page=0", "", 400)
	store.failure = sql.ErrNoRows
	get("/database-connections/"+id, id, 404)
}

func TestConnectionPatchPreservesDestinationAndHidesSecrets(t *testing.T) {
	store := &connectionTestStore{testStore: &testStore{}, inputs: []dbsource.Input{{Config: dbsource.Config{Name: "old", Driver: "postgresql", Host: "db.test", Port: 5432, Database: "test", Username: "reader", SSLMode: "verify-full"}}}}
	service := New(nil, store, store, store, store)
	patch := func(body string, want int) string {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest("PATCH", "/", strings.NewReader(body)), map[string]string{"connection_id": "bb794157-e588-41ae-972f-cc1fa7fbe7a1"})
		w := httptest.NewRecorder()
		service.ManageDatabaseConnections(w, req)
		if w.Code != want || strings.Contains(w.Body.String(), "hidden-value") || strings.Contains(w.Body.String(), `"password"`) {
			t.Fatal(w)
		}
		return w.Body.String()
	}
	for _, bad := range []string{`{}`, `{"name":"renamed","name":"dup"}`, `{"name":null}`, `{"port":0}`, `{"host":"other.test"}`, `{"sslMode":"disable"}`, `{"password":""}`, `{"foo":"x"}`, `{"name":"x"}{}`, `{"databaseConnection":{}}`, `{"databaseConnection":{"connectionName":"new"},"name":"x"}`} {
		patch(bad, 400)
	}
	if len(store.inputs) != 1 {
		t.Fatal("invalid changes persisted")
	}
	if got := patch(`{"name":"local"}`, 200); !strings.Contains(got, `"name":"local"`) || !strings.Contains(got, `"host":"db.test"`) {
		t.Fatal(got)
	}
	got := patch(`{"databaseConnection":{"connectionName":"remote","databaseType":"MYSQL","host":"mysql.test","port":3306,"password":"hidden-value"}}`, 200)
	if !strings.Contains(got, `"databaseConnection"`) || !strings.Contains(got, `"connectionName":"remote"`) || store.inputs[2].Driver != "mysql" || store.inputs[2].Password != "hidden-value" {
		t.Fatal(got)
	}
	store.failure = sql.ErrNoRows
	patch(`{"name":"gone"}`, 404)
}
