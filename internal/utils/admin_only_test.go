package utils

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminRouteRequiresVerifiedAdministrator(t *testing.T) {
	handler := AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		role string
		want int
	}{{"", 403}, {"user", 403}, {"admin", 204}} {
		req := httptest.NewRequest("POST", "/", nil)
		req.Header.Set("role", "admin")
		if tc.role != "" {
			req = req.WithContext(context.WithValue(req.Context(), principalKey{}, Principal{Username: "tester", Role: tc.role}))
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Fatalf("verified role %q: got %d", tc.role, w.Code)
		}
	}
}

func TestConfiguredAccountCanUseAdminRouteAfterLogin(t *testing.T) {
	ConfigureAuth("operator", "test-password", "test-secret-with-at-least-32-bytes")
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"operator","pwd":"test-password"}`)))
	var response AuthResponse
	if login.Code != 200 || json.Unmarshal(login.Body.Bytes(), &response) != nil {
		t.Fatal("login failed")
	}
	req := httptest.NewRequest("POST", "/", nil)
	req.Header.Set("Authorization", "Bearer "+response.AccessToken)
	w := httptest.NewRecorder()
	AuthMiddleware(AdminOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))).ServeHTTP(w, req)
	if w.Code != 204 {
		t.Fatal("configured administrator rejected", w.Code)
	}
}
