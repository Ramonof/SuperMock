package utils

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/golang-jwt/jwt"
	"github.com/gorilla/mux"
)

func TestVerifyTokenAcceptsOnlyValidHS256(t *testing.T) {
	ConfigureAuth("user", "password", "test-secret")
	valid, err := getToken("alice")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyToken(valid); err != nil {
		t.Fatalf("valid token rejected: %v", err)
	}

	rsaToken := jwt.NewWithClaims(jwt.SigningMethodHS384, jwt.MapClaims{"name": "alice", "role": "redpill"})
	badAlgorithm, err := rsaToken.SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyToken(badAlgorithm); err == nil {
		t.Fatal("non-HS256 token accepted")
	}

	expired := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"name": "alice", "role": "redpill", "exp": time.Now().Add(-time.Hour).Unix()})
	expiredToken, err := expired.SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyToken(expiredToken); err == nil {
		t.Fatal("expired token accepted")
	}
	noExpiry := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"name": "alice", "role": "redpill"})
	noExpiryToken, err := noExpiry.SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := verifyToken(noExpiryToken); err == nil {
		t.Fatal("token without exp accepted")
	}
}

func TestAuthMiddlewareRejectsMalformedClaimsWithoutPanic(t *testing.T) {
	ConfigureAuth("user", "password", "test-secret")
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"name": 42, "role": "redpill"})
	signed, err := token.SignedString([]byte("test-secret"))
	if err != nil {
		t.Fatal(err)
	}
	handler := AuthMiddleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler called for invalid claims") }))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestBearerTokenRequiresBearerSchemeAndSingleToken(t *testing.T) {
	for _, input := range []string{"", "abc", "Basic abc", "Bearer", "Bearer a b"} {
		if _, ok := bearerToken(input); ok {
			t.Errorf("bearerToken(%q) unexpectedly succeeded", input)
		}
	}
	if token, ok := bearerToken("Bearer abc"); !ok || token != "abc" {
		t.Fatalf("got (%q, %v)", token, ok)
	}
}

type projectAccess map[int]string

func (access projectAccess) ProjectRole(_ context.Context, _, projectID int) (string, error) {
	return access[projectID], nil
}

type currentUser struct{ user models.User }

func (u currentUser) AuthenticateUser(context.Context, string, string) (models.User, error) {
	return u.user, nil
}
func (u currentUser) UserByID(context.Context, int) (models.User, error) { return u.user, nil }

func TestProjectAccessAndAdminOnly(t *testing.T) {
	ConfigureAuth("legacy", "password", "test-secret")
	userToken, err := getIdentityToken(models.User{ID: 9, Username: "alice", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	adminToken, err := getIdentityToken(models.User{ID: 1, Username: "root", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	endpoint := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	guarded := AuthMiddleware(ProjectAccess(projectAccess{4: "write"}, endpoint))
	for _, tc := range []struct {
		name, token string
		projectID   string
		want        int
	}{
		{"member can access assigned project", userToken, "4", http.StatusNoContent},
		{"member cannot access another project", userToken, "5", http.StatusForbidden},
		{"admin bypasses membership", adminToken, "5", http.StatusNoContent},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/projects/"+tc.projectID, nil)
			req = mux.SetURLVars(req, map[string]string{"project_id": tc.projectID})
			req.Header.Set("Authorization", "Bearer "+tc.token)
			res := httptest.NewRecorder()
			guarded.ServeHTTP(res, req)
			if res.Code != tc.want {
				t.Fatalf("status=%d, want %d; body=%s", res.Code, tc.want, res.Body.String())
			}
		})
	}

	adminHandler := AuthMiddleware(AdminOnly(endpoint))
	req := httptest.NewRequest(http.MethodPost, "/users", nil)
	req.Header.Set("Authorization", "Bearer "+userToken)
	res := httptest.NewRecorder()
	adminHandler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("regular user admin route status=%d, want %d", res.Code, http.StatusForbidden)
	}
}

func TestMiddlewareUsesCurrentDatabaseRole(t *testing.T) {
	ConfigureIdentityAuth("test-secret", currentUser{user: models.User{ID: 9, Username: "alice", Role: "user"}})
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	token, err := getIdentityToken(models.User{ID: 9, Username: "alice", Role: "admin"})
	if err != nil {
		t.Fatal(err)
	}
	handler := AuthMiddleware(AdminOnly(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("stale admin token should not grant access") })))
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusForbidden {
		t.Fatalf("stale admin token status=%d, want %d", res.Code, http.StatusForbidden)
	}
}

type failingAccess struct{}

func (failingAccess) ProjectRole(context.Context, int, int) (string, error) {
	return "", errors.New("database unavailable")
}

func TestProjectAccessFailsClosedOnStorageError(t *testing.T) {
	ConfigureAuth("legacy", "password", "test-secret")
	token, err := getIdentityToken(models.User{ID: 9, Username: "alice", Role: "user"})
	if err != nil {
		t.Fatal(err)
	}
	handler := AuthMiddleware(ProjectAccess(failingAccess{}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("handler called after storage error") })))
	req := httptest.NewRequest(http.MethodGet, "/projects/4", nil)
	req = mux.SetURLVars(req, map[string]string{"project_id": "4"})
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d, want %d", res.Code, http.StatusInternalServerError)
	}
}

type linkedUser struct {
	currentUser
	linkID int64
}

func (s *linkedUser) UserByOIDCLink(_ context.Context, id int, linkID int64) (models.User, error) {
	if id != s.user.ID || linkID != s.linkID {
		return models.User{}, errors.New("unlinked")
	}
	return s.user, nil
}

func TestOIDCSessionRequiresLiveLinkAndCurrentRole(t *testing.T) {
	const linkID int64 = 9007199254740993
	store := &linkedUser{currentUser: currentUser{user: models.User{ID: 13, Username: "reader", Role: "admin"}}, linkID: linkID}
	ConfigureIdentityAuth("test-secret", store)
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	deadline := time.Now().Add(30 * time.Minute)
	session, err := OIDCSession(store.user, linkID, deadline)
	if err != nil {
		t.Fatal(err)
	}
	token := session.AccessToken
	claims, err := verifyToken(token)
	if err != nil || int64(claims.(jwt.MapClaims)["exp"].(float64)) != deadline.Unix() {
		t.Fatal("provider expiry not honored", err)
	}
	verify := func(raw string, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/validate-token", nil)
		req.Header.Set("Authorization", "Bearer "+raw)
		w := httptest.NewRecorder()
		ValidateToken(w, req)
		if w.Code != status {
			t.Fatalf("status %d, want %d", w.Code, status)
		}
	}
	verify(token, 200)
	store.user.Role = "user"
	if p, ok := currentPrincipal(context.Background(), claims); !ok || p.Role != "user" {
		t.Fatal("stale role")
	}
	local, err := getIdentityToken(store.user)
	if err != nil {
		t.Fatal(err)
	}
	store.linkID++
	verify(token, 401)
	verify(local, 200)
	ConfigureAuth("reader", "password", "test-secret")
	verify(token, 401)
	if _, err := OIDCSession(store.user, linkID, time.Now().Add(-time.Second)); err == nil {
		t.Fatal("expired ID token")
	}
	if _, err := OIDCSession(store.user, 0, deadline); err == nil {
		t.Fatal("missing binding")
	}
	extended, err := OIDCSession(store.user, linkID, time.Now().Add(48*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	c, err := verifyToken(extended.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	m := c.(jwt.MapClaims)
	if m["exp"].(float64)-m["iat"].(float64) != 43200 {
		t.Fatal("local session limit exceeded")
	}
}
