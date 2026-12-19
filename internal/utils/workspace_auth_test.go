package utils

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestPersonalWorkspaceSessions(t *testing.T) {
	key, digest, err := NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	original := models.User{ID: 42, Username: "alex", Role: "user"}
	configure := func(user models.User) { ConfigureIdentityAuth("test", patStore{currentUser{user}, digest}) }
	configure(original)
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	old, err := getIdentityToken(original)
	if err != nil {
		t.Fatal(err)
	}
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) })
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := PrincipalFromContext(r.Context())
		if !ok || p.Workspace != "private" || p.UserID != 42 {
			t.Fatal(p)
		}
		w.WriteHeader(204)
	})
	routed := WorkspaceAuthMiddleware(private)(root)
	expect := func(handler http.Handler, token string, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/v1/projects", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Workspace", "forged")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
	}
	expect(routed, old, 202)
	user := original
	user.Workspace = "private"
	configure(user)
	expect(routed, old, 401)
	fresh, err := getIdentityToken(user)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{fresh, key} {
		expect(routed, token, 204)
		expect(AuthMiddleware(root), token, 403)
	}
	configure(original)
	expect(routed, fresh, 401)
}
