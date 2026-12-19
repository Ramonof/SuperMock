package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type accessTestStore struct {
	*testStore
	role, grant, rename string
}

func (s *accessTestStore) AccessibleSources(_ context.Context, user int, admin bool, id int) ([]models.SourceEntry, error) {
	if user != 8 || admin || s.role == "" {
		return nil, nil
	}
	return []models.SourceEntry{{ID: 7, Name: "stock", ProjectID: 3, Kind: "database", Role: s.role}}, nil
}
func (s *accessTestStore) SourceSubjects(context.Context, int) ([]models.SourceSubject, error) {
	return []models.SourceSubject{}, nil
}
func (s *accessTestStore) SetSourceRole(_ context.Context, source int, kind string, id int, role string) error {
	if source == 7 && kind == "team" && id == 6 {
		s.grant = role
	}
	return nil
}
func (s *accessTestStore) RenameDatabaseSource(ctx context.Context, project int, old, name string) error {
	if id, ok := models.SourceScope(ctx); ok && id == 7 && project == 3 && old == "stock" {
		s.rename = name
	}
	return nil
}

func TestDelegatedSourcePermissions(t *testing.T) {
	store := &accessTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	r := mux.NewRouter()
	service.RegisterSourceAccess(r)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/data-sources/7/roles", nil)
	req.Header.Set("role", "admin")
	r.ServeHTTP(w, req)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	call := func(role, method, body string, grant bool, want int) {
		t.Helper()
		store.role = role
		vars := map[string]string{"source_id": "7"}
		if grant {
			vars["action"] = "roles"
			vars["kind"] = "team"
			vars["subject_id"] = "6"
		}
		w := httptest.NewRecorder()
		request := mux.SetURLVars(httptest.NewRequest(method, "/", strings.NewReader(body)), vars)
		service.accessAs(w, request, utils.Principal{UserID: 8, Role: "user"})
		if w.Code != want {
			t.Fatal(role, method, w.Code, w.Body.String())
		}
	}
	call("", "GET", "", false, 404)
	call("viewer", "PUT", `{"name":"no"}`, false, 403)
	call("editor", "DELETE", "", false, 403)
	call("editor", "PUT", `{"name":"new","connectionId":"other"}`, false, 400)
	call("editor", "PUT", `{"name":"new"}`, false, 204)
	if store.rename != "new" {
		t.Fatal(store.rename)
	}
	call("editor", "GET", "", true, 403)
	call("editor", "PUT", `{"role":"admin"}`, true, 403)
	call("admin", "PUT", `{"role":"other"}`, true, 400)
	if store.grant != "" {
		t.Fatal(store.grant)
	}
	call("admin", "PUT", `{"role":"viewer"}`, true, 204)
	if store.grant != "viewer" {
		t.Fatal(store.grant)
	}
	call("admin", "DELETE", "", true, 204)
	if store.grant != "" {
		t.Fatal(store.grant)
	}
}
