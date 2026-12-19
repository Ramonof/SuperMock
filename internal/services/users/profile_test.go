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

type profileStore struct {
	Store
	role        string
	listedID    int
	listedAdmin bool
}

func (s *profileStore) SourcePage(_ context.Context, id int, admin bool, _ int, _ string, _, _ int) ([]models.SourceEntry, int, error) {
	s.listedID, s.listedAdmin = id, admin
	return []models.SourceEntry{}, 0, nil
}

func (s *profileStore) AuthenticateUser(ctx context.Context, _, _ string) (models.User, error) {
	return s.UserByID(ctx, 7)
}

func (s *profileStore) UserByID(_ context.Context, id int) (models.User, error) {
	if id == 7 {
		return models.User{ID: 7, Username: "me", Role: s.role}, nil
	}
	if id == 8 {
		return models.User{ID: 8, Username: "other", Role: "user", PasswordHash: "private"}, nil
	}
	return models.User{}, sql.ErrNoRows
}

func TestProfileAccessUsesCurrentIdentity(t *testing.T) {
	store := &profileStore{role: "user"}
	utils.ConfigureIdentityAuth("test-secret", store)
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"me","pwd":"example"}`)))
	var auth utils.AuthResponse
	if err := json.Unmarshal(login.Body.Bytes(), &auth); err != nil || auth.AccessToken == "" {
		t.Fatal("login failed", err)
	}
	router := mux.NewRouter()
	router.Use(utils.AuthMiddleware)
	router.HandleFunc("/api/v1/users/{user_id}", New(store).Profile)
	router.HandleFunc("/api/v1/users/{user_id}/{collection:data-sources}", New(store).Profile)
	get := func(id string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/users/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), auth.AccessToken) {
			t.Fatalf("invalid profile response for %q, status %d", id, w.Code)
		}
		return w
	}
	if w := get("self", 307); w.Header().Get("Location") != "/api/v1/users/7" || w.Body.Len() != 0 {
		t.Fatal("unexpected profile redirect")
	}
	if !strings.Contains(get("7", 200).Body.String(), `"user":"me"`) {
		t.Fatal("profile mismatch")
	}
	get("0", 400)
	get("8", 403)
	get("900", 403)
	get("8/data-sources", 403)
	if store.listedID != 0 {
		t.Fatal("directory queried before authorization")
	}
	get("self/data-sources", 200)
	if store.listedID != 7 || store.listedAdmin {
		t.Fatal("incorrect self permissions")
	}
	store.role = "admin"
	if !strings.Contains(get("8", 200).Body.String(), `"user":"other"`) {
		t.Fatal("administrator could not look up account")
	}
	get("900", 404)
	get("self/data-sources", 200)
	if store.listedID != 7 || !store.listedAdmin {
		t.Fatal("missing administrator permissions")
	}
	get("8/data-sources", 200)
	if store.listedID != 8 || store.listedAdmin {
		t.Fatal("administrator privileges leaked into another account's directory")
	}
}
