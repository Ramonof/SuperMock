package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type accessTestStore struct {
	*testStore
	role, grant, rename, filter string
	limit, offset               int
}

func (s *accessTestStore) SourcePage(_ context.Context, user int, admin bool, id int, filter string, limit, offset int) ([]models.SourceEntry, int, error) {
	s.filter, s.limit, s.offset = filter, limit, offset
	if user != 8 || admin || s.role == "" {
		return []models.SourceEntry{}, 0, nil
	}
	return []models.SourceEntry{{ID: 7, Name: "stock", ProjectID: 3, Kind: "database", Role: s.role}}, 5, nil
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

func TestSourceDirectoryPage(t *testing.T) {
	store := &accessTestStore{testStore: &testStore{}, role: "viewer"}
	service := New(nil, store, store, store, store)
	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.accessAs(w, httptest.NewRequest("GET", "/api/v1/data-sources"+query, nil), utils.Principal{UserID: 8, Role: "user"})
		return w
	}
	if w := get(""); w.Code != 200 || !strings.HasPrefix(w.Body.String(), "[") || store.limit != 0 {
		t.Fatal(w)
	}
	var result struct {
		DataSources []models.SourceEntry
		Meta        map[string]int
		Links       map[string]string
	}
	w := get("?q=Sto%26ck&page=2&limit=2")
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || store.filter != "Sto&ck" || store.limit != 2 || store.offset != 2 || len(result.DataSources) != 1 || result.Meta["start"] != 3 || result.Meta["totalPages"] != 3 || result.Links["next"] != "/api/v1/data-sources?limit=2&page=3&q=Sto%26ck" || result.Links["previous"] == "" {
		t.Fatal(w, err)
	}
	if w := get("?q=stock"); w.Code != 200 || store.limit != 20 || store.offset != 0 {
		t.Fatal(w)
	}
	for _, query := range []string{"?q=%00", "?q=%ff", "?page=0", "?page=-1", "?limit=101", "?limit=0", "?page=2&page=1", "?page=abc", "?page=999999999999999999999"} {
		if w := get(query); w.Code != 400 {
			t.Fatal(query, w)
		}
	}
}
