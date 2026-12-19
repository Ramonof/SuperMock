package rest

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt"
)

func TestMockAuthOIDCProvider(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var discovery, keys atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		issuer := "https://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			discovery.Add(1)
			_ = out.Encode(map[string]string{"issuer": issuer, "jwks_uri": issuer + "/keys"})
		case "/unsafe/.well-known/openid-configuration":
			_ = out.Encode(map[string]string{"issuer": issuer + "/unsafe", "jwks_uri": "https://other.example/keys"})
		case "/keys":
			keys.Add(1)
			_ = out.Encode(map[string]any{"keys": []any{map[string]string{"kid": "test", "kty": "RSA", "alg": "RS256", "e": "AQAB", "n": base64.RawURLEncoding.EncodeToString(key.N.Bytes())}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	t.Setenv("SUPERMOCK_MOCK_OIDC_ISSUERS", server.URL+", "+server.URL+"/unsafe")
	t.Setenv("SUPERMOCK_MOCK_OIDC_JWKS_ORIGINS", "")
	store := &mockAuthTestStore{testStore: &testStore{}}
	service := New(nil, store, store, store, store)
	for _, issuer := range service.mockIssuers {
		issuer.client.Transport = server.Client().Transport
	}
	policy, ok := service.oidcSettings(mockAuthInput{Kind: "oidc", Issuer: server.URL, Audiences: []string{"orders", "items"}})
	if !ok || policy.Header != "Authorization" {
		t.Fatal(policy)
	}
	store.auth = policy
	issue := func(overrides jwt.MapClaims) string {
		now := time.Now()
		claims := jwt.MapClaims{"iss": server.URL, "sub": "caller", "aud": []string{"items", "extra", "orders"}, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix()}
		for k, v := range overrides {
			claims[k] = v
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test"
		signed, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}
	check := func(status int, values ...string) {
		t.Helper()
		r := httptest.NewRequest("GET", "/projects/1/test", nil)
		for _, v := range values {
			r.Header.Add(store.auth.Header, v)
		}
		w := httptest.NewRecorder()
		forwarded := service.authorizeMock(w, r, 1)
		if w.Code != status || (forwarded != nil) != (status == 200) {
			t.Fatalf("got %d want %d", w.Code, status)
		}
		if forwarded != nil && forwarded.Header.Get(store.auth.Header) != "" {
			t.Fatal("exposed JWT")
		}
		if status == 401 && w.Header().Get("WWW-Authenticate") == "" {
			t.Fatal("missing bearer challenge")
		}
	}
	good := issue(nil)
	check(401)
	check(401, good, good)
	check(401, "Basic "+good)
	if discovery.Load() != 0 {
		t.Fatal("unexpected discovery")
	}
	check(200, "Bearer "+good)
	check(200, good)
	if discovery.Load() != 1 || keys.Load() != 1 {
		t.Fatal("provider cache not reused")
	}
	check(401, issue(jwt.MapClaims{"aud": "orders"}))
	check(401, issue(jwt.MapClaims{"iss": server.URL + "/wrong"}))
	check(401, issue(jwt.MapClaims{"exp": time.Now().Add(-time.Minute).Unix()}))
	check(401, issue(jwt.MapClaims{"nbf": time.Now().Add(15 * time.Second).Unix()}))
	check(401, issue(jwt.MapClaims{"iat": time.Now().Add(time.Hour).Unix()}))
	check(401, good+"invalid")
	store.auth.Header = "X-Identity"
	store.auth.Audiences = nil
	check(200, issue(jwt.MapClaims{"aud": "other"}))
	store.auth.Issuer = server.URL + "/unsafe"
	check(503, good)
	store.auth.Issuer = "https://unconfigured.example"
	check(503, good)
}

func TestMockAuthOIDCSettings(t *testing.T) {
	const issuer = "https://id.example/realm"
	t.Setenv("SUPERMOCK_MOCK_OIDC_ISSUERS", issuer+",http://example.org, https://user@example.org")
	s := &Rest{mockIssuers: loadMockIssuers()}
	if len(s.mockIssuers) != 1 {
		t.Fatal("accepted an invalid issuer")
	}
	for _, in := range []mockAuthInput{
		{Issuer: "https://id.example/other"},
		{Issuer: issuer, Header: "Bad Header"},
		{Issuer: issuer, Password: "unexpected"},
		{Issuer: issuer, Audiences: []string{"same", "same"}},
		{Issuer: issuer, Audiences: []string{" "}},
		{Issuer: issuer, Audiences: make([]string, 33)},
	} {
		if _, ok := s.oidcSettings(in); ok {
			t.Fatal("accepted invalid policy")
		}
	}
}
