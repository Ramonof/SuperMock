package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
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

func (s *organisationFixture) DeleteRegularUser(_ context.Context, id int) error {
	s.listedID = id
	return nil
}
