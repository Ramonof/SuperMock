package rest

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type mockAuthTestStore struct {
	*testStore
	auth  models.MockAuth
	err   error
	reads int
}

func (s *mockAuthTestStore) MockAuth(context.Context, int) (models.MockAuth, error) {
	return s.auth, s.err
}
func (s *mockAuthTestStore) SetMockAuth(_ context.Context, _ int, auth models.MockAuth) error {
	s.auth = auth
	return s.err
}
func (s *mockAuthTestStore) Stubs(ctx context.Context, project string) ([]models.RestStub, error) {
	s.reads++
	return s.testStore.Stubs(ctx, project)
}

func TestMockAuthBasic(t *testing.T) {
	password := strings.Repeat("x", 72)
	auth, ok := (mockAuthInput{Kind: "basic", Username: "robot", Password: password}).basicSettings()
	if !ok || auth.Secret == password {
		t.Fatal("expected a password verifier")
	}
	store := &mockAuthTestStore{testStore: &testStore{stubs: []models.RestStub{{ID: 1, ProjectId: 1, Method: "GET", Path: "/private", Type: "text", ResponseStatus: 200, ResponseBody: "ok", QueryParams: "{}", ResponseHeaders: "{}"}}}, auth: auth}
	service := New(nil, store, store, store, store)
	request := func() *http.Request { return httptest.NewRequest("GET", "/projects/1/private", nil) }
	for _, tc := range []struct {
		user, pwd string
		duplicate bool
	}{
		{"", "", false}, {"wrong", password, false}, {"robot", "wrong", false}, {"robot", password + "z", false}, {"robot", password, true},
	} {
		r := request()
		if tc.user != "" {
			r.SetBasicAuth(tc.user, tc.pwd)
		}
		if tc.duplicate {
			r.Header.Add("Authorization", "Bearer extra")
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != 401 || !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic ") {
			t.Fatal(w.Code, w.Header())
		}
	}
	for _, failure := range []error{nil, errors.New("offline")} {
		store.auth.Kind = "unknown"
		if failure != nil {
			store.auth.Kind = "none"
		}
		store.err = failure
		w := httptest.NewRecorder()
		service.ServeStub(w, request())
		if w.Code != 503 {
			t.Fatal(w.Code)
		}
	}
	if store.reads != 0 || len(store.logs) != 0 {
		t.Fatal("denied request reached stubs or journal")
	}
	store.err = nil
	store.auth = auth
	r := request()
	r.SetBasicAuth("robot", password)
	clean := service.authorizeMock(httptest.NewRecorder(), r, 1)
	if clean == nil || clean.Header.Get("Authorization") != "" || r.Header.Get("Authorization") == "" {
		t.Fatal("credentials must be removed from the downstream copy only")
	}
	w := httptest.NewRecorder()
	service.ServeStub(w, r)
	if w.Code != 200 || w.Body.String() != "ok" || store.reads != 1 || len(store.logs) != 1 {
		t.Fatal(w.Code, w.Body.String(), store.reads, len(store.logs))
	}
	store.auth.Kind = "none"
	if service.authorizeMock(httptest.NewRecorder(), r, 1) != r {
		t.Fatal("public project must preserve request headers")
	}
}

func TestMockAuthRejectsInvalidSettings(t *testing.T) {
	for _, in := range []mockAuthInput{
		{Kind: "unknown", Username: "robot", Password: "abc"},
		{Kind: "basic", Username: "  ", Password: "abc"},
		{Kind: "basic", Username: "foo:bar", Password: "abc"},
		{Kind: "basic", Username: "foo\n", Password: "abc"},
		{Kind: "basic", Username: "robot", Password: ""},
		{Kind: "basic", Username: "robot", Password: "a\x00b"},
		{Kind: "basic", Username: "robot", Password: strings.Repeat("я", 37)},
	} {
		if _, ok := in.basicSettings(); ok {
			t.Fatal("accepted invalid settings")
		}
	}
}
