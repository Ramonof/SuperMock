// Test-only identity provider. Run inside the disposable API network with
// port 58443 published exclusively on the loopback interface.
package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/golang-jwt/jwt"
	"golang.org/x/oauth2"
)

const issuer = "https://127.0.0.1:58443"

func main() {
	callback := os.Getenv("TEST_REDIRECT_URI")
	secret := os.Getenv("TEST_CLIENT_SECRET")
	if callback == "" || secret == "" {
		log.Fatal("missing test client settings")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		log.Fatal(err)
	}
	var codes sync.Map
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = out.Encode(map[string]string{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys"})
		case "/keys":
			_ = out.Encode(map[string]any{"keys": []any{map[string]string{"kid": "fixture", "kty": "RSA", "alg": "RS256", "e": "AQAB",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes())}}})
		case "/mock-client-token":
			now := time.Now()
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": issuer, "sub": "caller", "aud": []string{"stock", "orders"}, "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()})
			token.Header["kid"] = "fixture"
			signed, err := token.SignedString(key)
			if err != nil {
				http.Error(w, "could not sign mock caller", 500)
				return
			}
			_ = out.Encode(map[string]string{"access_token": signed})
		case "/authorize":
			q := r.URL.Query()
			if q.Get("redirect_uri") != callback || q.Get("client_id") != "browser" || q.Get("response_type") != "code" ||
				q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || q.Get("state") == "" {
				http.Error(w, "invalid authorization request", 400)
				return
			}
			code := oauth2.GenerateVerifier()
			codes.Store(code, q)
			http.Redirect(w, r, callback+"?"+url.Values{"state": {q.Get("state")}, "code": {code}}.Encode(), 302)
		case "/token":
			name, pw, auth := r.BasicAuth()
			raw, ok := codes.LoadAndDelete(r.FormValue("code"))
			if !ok || !auth || name != "browser" || pw != secret || r.FormValue("redirect_uri") != callback ||
				oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != raw.(url.Values).Get("code_challenge") {
				http.Error(w, "invalid token request", 400)
				return
			}
			now := time.Now()
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iss": issuer, "sub": "test-subject", "aud": "browser",
				"nonce": raw.(url.Values).Get("nonce"), "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(), "role": "admin"})
			token.Header["kid"] = "fixture"
			id, err := token.SignedString(key)
			if err != nil {
				http.Error(w, "could not sign test identity", 500)
				return
			}
			_ = out.Encode(map[string]string{"id_token": id, "token_type": "Bearer", "access_token": "provider-only"})
		default:
			http.NotFound(w, r)
		}
	})
	s := httptest.NewUnstartedServer(handler)
	_ = s.Listener.Close()
	s.Listener, err = net.Listen("tcp4", ":58443")
	if err != nil {
		log.Fatal(err)
	}
	s.StartTLS()
	defer s.Close()
	cert := s.Certificate()
	if err = os.WriteFile("/tmp/oidc.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); err != nil {
		log.Fatal(err)
	}
	hash := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	if err = os.WriteFile("/tmp/oidc.spki", []byte(base64.StdEncoding.EncodeToString(hash[:])), 0600); err != nil {
		log.Fatal(err)
	}
	select {}
}
