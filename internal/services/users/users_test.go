package users

import (
	"context"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type userDirectory struct {
	Store
	user models.User
	err  error
}

func (d *userDirectory) CreateUser(_ context.Context, name, password, role string) (models.User, error) {
	d.user = models.User{ID: 7, Username: name, Role: role, PasswordHash: "never-publish"}
	return d.user, d.err
}
func (d *userDirectory) AddProjectMember(context.Context, int, int) error { return d.err }

func TestUserPayloadAndRole(t *testing.T) {
	db := &userDirectory{}
	service := New(db)
	create := func(body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		service.Create(w, httptest.NewRequest("POST", "/users", strings.NewReader(body)))
		if w.Code != want || strings.Contains(w.Body.String(), "never-publish") {
			t.Fatal("unexpected creation response", w.Code)
		}
	}
	const valid = `{"username":"  alice ","password":"twelve-bytes"}`
	for _, bad := range []string{valid + "{}", `{"username":"x","password":"short"}`,
		`{"username":"x","password":"twelve-bytes","role":"unknown"}`,
		`{"username":"x","password":"twelve-bytes","id":10}`,
		`{"username":"x","password":"` + strings.Repeat("a", 73) + `"}`} {
		create(bad, 400)
	}
	if db.user.ID != 0 {
		t.Fatal("invalid account sent to storage")
	}
	create(valid, 201)
	if db.user.Role != "user" || db.user.Username != "alice" {
		t.Fatal("unexpected identity")
	}
	db.err = storage.ErrConflict
	create(valid, 409)
}

func TestAssignmentErrors(t *testing.T) {
	db := &userDirectory{}
	service := New(db)
	for _, tc := range []struct {
		err    error
		status int
	}{{sql.ErrNoRows, 404}, {errors.New("database unavailable"), 500}, {nil, 204}} {
		db.err = tc.err
		w := httptest.NewRecorder()
		req := mux.SetURLVars(httptest.NewRequest("PUT", "/", nil), map[string]string{"project_id": "1", "user_id": "2"})
		service.AddProjectMember(w, req)
		if w.Code != tc.status {
			t.Fatal(w.Code)
		}
	}
}
