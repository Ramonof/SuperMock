package users

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/golang-jwt/jwt"
	"github.com/gorilla/mux"
	"golang.org/x/oauth2"
)

type loginMemory struct {
	logins []models.User
	login  models.OIDCLogin
	issuer string
	link   int64
}

func (s *loginMemory) RecordLogin(_ context.Context, id int, name string) error {
	s.logins = append(s.logins, models.User{ID: id, Username: name})
	return nil
}

func (s *loginMemory) StartOIDCLogin(_ context.Context, v models.OIDCLogin) error {
	s.login = v
	return nil
}
func (s *loginMemory) ConsumeOIDCLogin(_ context.Context, v models.OIDCLogin) (string, error) {
	v.Nonce = s.login.Nonce
	if v != s.login {
		return "", sql.ErrNoRows
	}
	s.login = models.OIDCLogin{}
	return v.Nonce, nil
}
func (s *loginMemory) UserByOIDC(_ context.Context, issuer, sub string) (models.User, int64, error) {
	if issuer != s.issuer || sub != "linked" || s.link == 0 {
		return models.User{}, 0, sql.ErrNoRows
	}
	return models.User{ID: 42, Username: "local", Role: "user"}, s.link, nil
}
func (s *loginMemory) AuthenticateUser(context.Context, string, string) (models.User, error) {
	return models.User{}, sql.ErrNoRows
}
func (s *loginMemory) UserByOIDCLink(ctx context.Context, id int, link int64) (models.User, error) {
	if link != s.link || id != 42 {
		return models.User{}, sql.ErrNoRows
	}
	user, _, err := s.UserByOIDC(ctx, s.issuer, "linked")
	return user, err
}

func TestOIDCCodeExchangeWithHTTPSProvider(t *testing.T) {
	t.Run("web", func(t *testing.T) { testOIDCCodeExchange(t, false) })
	t.Run("cli", func(t *testing.T) { testOIDCCodeExchange(t, true) })
}

func testOIDCCodeExchange(t *testing.T, cli bool) {
	const webOrigin = "https://app.example"
	const cliCallback = "http://127.0.0.1:38719/cli/callback"
	origin, prefix, other, redirect := webOrigin, "", "cli/", webOrigin+"/login"
	if cli {
		origin, prefix, other, redirect = "", "cli/", "", cliCallback
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var issuer string
	type requestDetails struct{ nonce, challenge string }
	details := make(chan requestDetails, 1)
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = enc.Encode(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
				"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
		case "/keys":
			_ = enc.Encode(map[string]any{"keys": []any{map[string]string{"kty": "RSA", "kid": "test", "alg": "RS256", "e": "AQAB",
				"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes())}}})
		case "/token":
			req := <-details
			name, password, ok := r.BasicAuth()
			if !ok || name != "client" || password != "client-secret" || r.FormValue("redirect_uri") != redirect ||
				r.FormValue("grant_type") != "authorization_code" || oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != req.challenge {
				t.Error("invalid token exchange request")
				w.WriteHeader(400)
				return
			}
			now := time.Now()
			claims := jwt.MapClaims{"iss": issuer, "aud": "client", "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
				"nonce": req.nonce, "sub": "linked", "role": "admin", "email": "local@example.org"}
			code := r.FormValue("code")
			switch code {
			case "bad-nonce":
				claims["nonce"] = "another"
			case "wrong-client":
				claims["aud"] = "other"
			case "wrong-issuer":
				claims["iss"] = issuer + "/"
			case "expired":
				claims["exp"] = now.Add(-time.Minute).Unix()
			case "future":
				claims["iat"] = now.Add(10 * time.Minute).Unix()
			case "wrong-party":
				claims["azp"] = "someone-else"
			case "multiple":
				claims["aud"] = []string{"client", "other"}
			case "unlinked":
				claims["sub"] = "unknown"
			}
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			token.Header["kid"] = "test"
			signed, e := token.SignedString(key)
			if e != nil {
				t.Error(e)
			}
			if code == "bad-signature" {
				signed += "broken"
			}
			if code == "missing" {
				signed = ""
			}
			_ = enc.Encode(map[string]string{"access_token": "private-provider-token", "id_token": signed, "token_type": "Bearer"})
		default:
			t.Errorf("unexpected URL %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer provider.Close()
	issuer = provider.URL
	store := &loginMemory{issuer: issuer, link: 17}
	utils.ConfigureIdentityAuth("test-local-secret", store)
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	router := mux.NewRouter()
	s := singleSignOn{store: store, client: provider.Client(), secret: "client-secret", cliCallback: cliCallback,
		settings: models.OIDCLogin{Issuer: issuer, ClientID: "client", RedirectURI: "https://app.example/login"}}
	s.register(router)
	request := func(path string, body any, origin string, status int) string {
		t.Helper()
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", "/api/v1/sso/"+path, strings.NewReader(string(raw)))
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		out := w.Body.String()
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(out, "client-secret") || strings.Contains(out, "private-provider-token") {
			t.Fatalf("%s returned %d, want %d", path, w.Code, status)
		}
		return out
	}
	request("cli/start", nil, webOrigin, 403)
	request("start", nil, "https://other.example", 403)
	request("complete", map[string]string{"code": "bad"}, origin, 400)
	for _, code := range []string{"bad-nonce", "wrong-client", "wrong-issuer", "expired", "future", "wrong-party", "multiple", "bad-signature", "missing", "unlinked", "ok"} {
		var start struct{ AuthorizationURL, State, Verifier string }
		if err := json.Unmarshal([]byte(request(prefix+"start", nil, origin, 200)), &start); err != nil {
			t.Fatal(err)
		}
		location, err := url.Parse(start.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		q := location.Query()
		if q.Get("redirect_uri") != redirect || location.Path != "/authorize" || q.Get("scope") != "openid" || q.Get("state") != start.State || q.Get("nonce") == "" ||
			q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") != oauth2.S256ChallengeFromVerifier(start.Verifier) ||
			strings.Contains(start.AuthorizationURL, start.Verifier) {
			t.Fatal("invalid authorization request")
		}
		payload := map[string]string{"state": start.State, "verifier": oauth2.GenerateVerifier(), "code": code}
		request(prefix+"complete", payload, origin, 401)
		payload["verifier"] = start.Verifier
		details <- requestDetails{q.Get("nonce"), q.Get("code_challenge")}
		request(other+"complete", payload, "", 401)
		want := 401
		if code == "unlinked" {
			want = 403
		}
		if code == "ok" {
			want = 200
		}
		out := request(prefix+"complete", payload, origin, want)
		request(prefix+"complete", payload, origin, 401)
		if want != 200 && len(store.logins) != 0 {
			t.Fatal("rejected login was recorded")
		}
		if want == 200 {
			if len(store.logins) != 1 || store.logins[0].ID != 42 || store.logins[0].Username != "local" {
				t.Fatal("expected one authenticated local identity")
			}
			var auth utils.AuthResponse
			if json.Unmarshal([]byte(out), &auth) != nil || auth.Role != "user" || auth.User != "local" || auth.ID != 42 || auth.AccessToken == "" {
				t.Fatal("wrong local identity")
			}
			for _, want := range []int{200, 401} {
				r := httptest.NewRequest("GET", "/validate-token", nil)
				r.Header.Set("Authorization", "Bearer "+auth.AccessToken)
				w := httptest.NewRecorder()
				utils.ValidateToken(w, r)
				if w.Code != want {
					t.Fatal(w.Code)
				}
				store.link = 0
			}
		}
	}
}

func TestSSOConfigurationRequiresSecureEndpointsAndAnExplicitCallback(t *testing.T) {
	for _, tc := range []struct {
		issuer, callback, secret string
		enabled                  bool
	}{
		{"https://id.example", "https://app.example/login", "secret", true},
		{"https://id.example", "http://127.0.0.1:5173/login", "secret", true},
		{"https://id.example", "http://app.example/login", "secret", false},
		{"https://id.example", "https://app.example/login?return=evil", "secret", false},
		{"https://id.example", "https://app.example/other", "secret", false},
		{"http://id.example", "https://app.example/login", "secret", false},
		{"https://id.example", "https://app.example/login", "", false},
	} {
		t.Setenv("SUPERMOCK_OIDC_ISSUER", tc.issuer)
		t.Setenv("SUPERMOCK_OIDC_CLIENT_ID", "test-client")
		t.Setenv("SUPERMOCK_OIDC_CLIENT_SECRET", tc.secret)
		t.Setenv("SUPERMOCK_OIDC_REDIRECT_URI", tc.callback)
		router := mux.NewRouter()
		RegisterSSO(router, nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/sso", nil))
		var result map[string]bool
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || w.Code != 200 || len(result) != 1 || result["enabled"] != tc.enabled {
			t.Fatal(tc, w.Body)
		}
		if !tc.enabled {
			w = httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequest("POST", "/api/v1/sso/start", nil))
			if w.Code != 404 {
				t.Fatal(w.Code)
			}
		}
	}
}

func TestSSOCLIRequiresExplicitLoopbackCallback(t *testing.T) {
	t.Setenv("SUPERMOCK_OIDC_ISSUER", "https://id.example")
	t.Setenv("SUPERMOCK_OIDC_CLIENT_ID", "test-client")
	t.Setenv("SUPERMOCK_OIDC_CLIENT_SECRET", "secret")
	t.Setenv("SUPERMOCK_OIDC_REDIRECT_URI", "https://app.example/login")
	for _, address := range []string{"", "http://127.0.0.1:8765/cli/callback", "http://localhost:8765/cli/callback", "http://127.0.0.1:1/cli/callback", "http://127.0.0.1:08765/cli/callback", "http://127.0.0.1:65536/cli/callback", "http://127.0.0.1:8765/cli/callback?return=elsewhere", "http://127.0.0.1:8765/cli/callback#secret", "http://127.0.0.1:8765/login", "http://user@127.0.0.1:8765/cli/callback", "http://127.0.0.1.evil:8765/cli/callback", "https://app.example/cli/callback"} {
		t.Setenv("SUPERMOCK_OIDC_CLI_REDIRECT_URI", address)
		router := mux.NewRouter()
		RegisterSSO(router, nil)
		for _, path := range []string{"start", "complete"} {
			req := httptest.NewRequest("POST", "/api/v1/sso/cli/"+path, nil)
			req.Header.Set("Origin", "https://app.example")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			want := 404
			if address == "http://127.0.0.1:8765/cli/callback" {
				want = 403
			}
			if w.Code != want {
				t.Fatalf("%s: %d", address, w.Code)
			}
		}
	}
}
