package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/audit"
)

func TestVerifiedIdentitySuppliesAuditActor(t *testing.T) {
	ConfigureAuth("audit-user", "password", "audit-test-secret-at-least-32-characters")
	token, err := getToken("audit-user")
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("name", "forged")
	r.Header.Set("X-Audit-Actor", "forged")
	handler := AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := audit.Actor(r.Context()); got != "audit-user" {
			t.Fatalf("audit actor = %q", got)
		}
		w.WriteHeader(204)
	}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
}
