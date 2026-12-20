package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

type organisationFixture struct {
	*profileStore
	name string
}

func (s *organisationFixture) Organisation(_ context.Context, id string) (models.Organisation, error) {
	if id != "self" && id != "abc" {
		return models.Organisation{}, sql.ErrNoRows
	}
	return models.Organisation{ID: "abc", Name: s.name}, nil
}

func (s *organisationFixture) RenameOrganisation(ctx context.Context, id, name string) (models.Organisation, error) {
	if id != "abc" {
		return models.Organisation{}, sql.ErrNoRows
	}
	s.name = name
	return s.Organisation(ctx, id)
}

func TestOrganisationDirectory(t *testing.T) {
	s := &organisationFixture{profileStore: &profileStore{role: "user"}, name: "SuperMock"}
	utils.ConfigureIdentityAuth("test-secret", s)
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"me","pwd":"example"}`)))
	var auth utils.AuthResponse
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil || auth.AccessToken == "" {
		t.Fatal("login failed", err)
	}
	router := mux.NewRouter()
	router.Use(utils.AuthMiddleware)
	RegisterOrganisation(router.PathPrefix("/api/v1").Subrouter(), s)
	call := func(method, id, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/organisations/"+id, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if call("GET", "self", "", 200) != call("GET", "abc", "", 200) {
		t.Fatal("inconsistent identity")
	}
	call("GET", "unknown", "", 404)
	valid := `{"organisation":{"name":"  Новый проект  "}}`
	call("PUT", "abc", valid, 403)
	grant := `{"role":"organisation_admin"}`
	demote := `{"role":"organisation_member"}`
	call("PUT", "self/members/8/role", grant, 403)
	call("GET", "self/users", "", 403)
	call("DELETE", "abc/members/8", "", 403)
	s.role = "admin"
	call("GET", "unknown/users", "", 404)
	call("GET", "self/users?limit=0", "", 400)
	call("DELETE", "unknown/members/8", "", 404)
	call("DELETE", "abc/members/0", "", 400)
	if s.listedID != 0 {
		t.Fatal("invalid removal reached storage")
	}
	page := call("GET", "self/users?q=name&limit=2&page=2", "", 200)
	for _, part := range []string{`"id":"8"`, `"username":"name"`, `"emailAddress":"user@example.org"`, `"total":3`, `"organisation":"/api/v1/organisations/abc"`, `"teams":"/api/v1/users/8/teams"`} {
		if !strings.Contains(page, part) {
			t.Fatal(page)
		}
	}
	for _, bad := range []string{`{}`, `{"role":"admin"}`, grant + `{}`, `{"role":"organisation_member","id":2}`, strings.Repeat(" ", 1025) + grant} {
		call("PUT", "abc/members/8/role", bad, 400)
	}
	call("PUT", "self/members/0/role", grant, 400)
	call("PUT", "other/members/8/role", grant, 404)
	call("PUT", "self/members/7/role", demote, 409)
	call("PUT", "abc/members/12/role", grant, 404)
	call("PUT", "abc/members/8/role", grant, 204)
	call("PUT", "self/members/8/role", demote, 204)
	call("DELETE", "abc/members/7", "", 409)
	call("DELETE", "abc/members/10", "", 403)
	call("DELETE", "abc/members/12", "", 404)
	call("DELETE", "abc/members/8", "", 204)
	if s.listedID != 8 {
		t.Fatal("wrong member")
	}
	for _, body := range []string{`{}`, `{"organisation":{"name":" "}}`, `{"organisation":{"name":"a\nb"}}`,
		`{"organisation":{"name":"test","id":"123"}}`, valid + `{}`, `{"organisation":{"name":"` + strings.Repeat("я", 121) + `"}}`} {
		call("PUT", "abc", body, 400)
	}
	call("PUT", "other", valid, 404)
	if s.name != "SuperMock" {
		t.Fatal("unexpected change")
	}
	if call("PUT", "abc", valid, 200) != call("GET", "self", "", 200) || s.name != "Новый проект" {
		t.Fatal(s.name)
	}
}

func (s *organisationFixture) OrganisationMembers(_ context.Context, q string, limit, offset int) ([]models.OrganisationMember, int, error) {
	if q != "name" || limit != 2 || offset != 2 {
		return nil, 0, sql.ErrNoRows
	}
	return []models.OrganisationMember{{ID: 8, Username: "name", Role: "user", Email: "user@example.org"}}, 3, nil
}

func (s *organisationFixture) RemoveOrganisationMember(_ context.Context, actor, id int) error {
	if actor != 7 || id == 10 {
		return storage.ErrNotWorkspaceAdmin
	}
	if id == 7 {
		return storage.ErrConflict
	}
	if id != 8 {
		return sql.ErrNoRows
	}
	s.listedID = id
	return nil
}

func (s *organisationFixture) SetWorkspaceRole(_ context.Context, actor, target int, role string) error {
	if actor != 7 || role != "admin" && role != "user" {
		return storage.ErrNotWorkspaceAdmin
	}
	if target == 7 && role == "user" {
		return storage.ErrLastWorkspaceAdmin
	}
	if target != 8 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *organisationFixture) WorkspaceUsage(ctx context.Context, id string) (models.WorkspaceUsage, error) {
	org, err := s.Organisation(ctx, id)
	return models.WorkspaceUsage{ID: org.ID, StubCalledCount: 42}, err
}
