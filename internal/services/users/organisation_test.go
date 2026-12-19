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
	s.role = "admin"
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
