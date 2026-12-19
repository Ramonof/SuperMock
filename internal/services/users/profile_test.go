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
	email       string
	optIn       bool
	writes      int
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

func (s *profileStore) UserProfile(ctx context.Context, id int) (models.UserProfile, error) {
	u, err := s.UserByID(ctx, id)
	return models.UserProfile{User: u, EmailAddress: s.email, MarketingOptIn: s.optIn}, err
}

func (s *profileStore) UpdateUserProfile(ctx context.Context, id int, email string, optIn bool, share *bool) (models.UserProfile, error) {
	s.writes++
	s.listedID, s.email, s.optIn = id, email, optIn
	return s.UserProfile(ctx, id)
}

func TestProfileUpdateRequiresOwnerAndExplicitConsent(t *testing.T) {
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
	router.HandleFunc("/users/{user_id}", New(store).Profile)
	request := func(method, id, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/users/"+id, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+auth.AccessToken)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d, want %d: %s", w.Code, want, w.Body)
		}
		return w.Body.String()
	}
	valid := `{"user":{"emailAddress":" user+work@example.com ","marketingOptIn":true}}`
	request("PUT", "8", valid, 403)
	store.role = "admin"
	request("PUT", "8", valid, 403)
	store.role = "user"
	for _, body := range []string{
		`{}`, `{"user":{"emailAddress":"","marketingOptIn":false,"shareDirectoryEmail":true}}`, `{"user":{"emailAddress":"a@b.net"}}`, `{"user":{"marketingOptIn":false}}`,
		`{"user":{"emailAddress":"","marketingOptIn":true}}`,
		`{"user":{"emailAddress":"bad","marketingOptIn":false}}`,
		`{"user":{"emailAddress":"A <a@b.net>","marketingOptIn":true}}`,
		`{"user":{"emailAddress":"a@b.net","marketingOptIn":null}}`,
		`{"user":{"emailAddress":"a@b.net","marketingOptIn":true,"role":"admin"}}`,
		valid + "{}", strings.Repeat(" ", 4097) + valid,
	} {
		request("PUT", "self", body, 400)
	}
	if store.writes != 0 {
		t.Fatal("unauthorized or invalid write")
	}
	out := request("PUT", "self", valid, 200)
	if store.writes != 1 || store.listedID != 7 || store.email != "user+work@example.com" || !store.optIn ||
		!strings.Contains(out, `"marketingOptIn":true`) || out != request("GET", "7", "", 200) {
		t.Fatal(out)
	}
	request("PUT", "7", `{"user":{"emailAddress":"","marketingOptIn":false}}`, 200)
	if store.email != "" || store.optIn || store.writes != 2 {
		t.Fatal("could not clear contact settings")
	}
}
