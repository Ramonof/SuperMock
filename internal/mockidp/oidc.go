// Package mockidp implements test identity providers. All users, grants and
// signing keys belong to a mock project, independent of SuperMock login.
package mockidp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockjwt"
)

const (
	authPath       = "/o/oauth2/v2/auth"
	deviceGrant    = "urn:ietf:params:oauth:grant-type:device_code"
	sessionContext = "supermock.oidc"
)

func OIDCRoute(method, path string) bool {
	switch path {
	case "/.well-known/openid-configuration", "/oauth2/v3/certs":
		return method == "GET"
	case "/token", "/revoke", "/device/code":
		return method == "POST"
	case authPath, "/device", "/v1/userinfo":
		return method == "GET" || method == "POST"
	}
	return false
}

type Reply struct {
	Status int
	Header http.Header
	Body   []byte
}

func respond(status int, content string, body []byte) Reply {
	h := make(http.Header)
	h.Set("Content-Type", content)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	return Reply{status, h, body}
}

type object = map[string]any

func jsonReply(status int, value any) Reply {
	raw, err := json.Marshal(value)
	if err != nil {
		return respond(500, "text/plain", []byte("invalid mock response"))
	}
	return respond(status, "application/json", raw)
}
func failure(code string) Reply { return jsonReply(400, object{"error": code}) }

type Transaction func(func(models.DynamicState) error) error
type OIDC struct {
	Issuer string
	Keys   func() (*mockjwt.Keys, error)
	Update Transaction
}

func (p OIDC) discovery() Reply {
	return jsonReply(200, object{
		"issuer": p.Issuer, "authorization_endpoint": p.Issuer + authPath,
		"token_endpoint": p.Issuer + "/token", "userinfo_endpoint": p.Issuer + "/v1/userinfo",
		"jwks_uri": p.Issuer + "/oauth2/v3/certs", "revocation_endpoint": p.Issuer + "/revoke",
		"device_authorization_endpoint": p.Issuer + "/device/code",
		"scopes_supported":              []string{"openid", "email", "profile", "offline_access"},
		"grant_types_supported":         []string{"authorization_code", "refresh_token", deviceGrant},
		"response_types_supported":      []string{"code"}, "subject_types_supported": []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post", "none"},
	})
}

// Reject ambiguous parameters. Never buffer a slow client while holding a
// state transaction. Token requests and sign-in forms use URL encoding.
func parameters(r *http.Request) (url.Values, error) {
	raw := r.URL.RawQuery
	if r.Method == "POST" {
		b, err := io.ReadAll(io.LimitReader(r.Body, 65537))
		if err != nil {
			return nil, err
		}
		raw = string(b)
	}
	if len(raw) > 65536 {
		return nil, errors.New("request too large")
	}
	v, err := url.ParseQuery(raw)
	if err != nil {
		return nil, err
	}
	for _, vs := range v {
		if len(vs) != 1 || len(vs[0]) > 4096 || strings.ContainsRune(vs[0], 0) {
			return nil, errors.New("invalid field")
		}
	}
	if user, _, ok := r.BasicAuth(); ok {
		id, err := url.QueryUnescape(user)
		if err != nil || v.Has("client_id") && v.Get("client_id") != id {
			return nil, errors.New("invalid client")
		}
		v.Set("client_id", id)
	}
	return v, nil
}

type profile struct {
	Email  string
	Given  string
	Family string
}
type grant struct {
	Kind      string
	Expires   int64
	Issuer    string
	Client    string
	Scope     string
	Nonce     string
	State     string
	Redirect  string
	Challenge string
	User      profile
	UserCode  string
	Denied    bool
}
type sessions map[string]grant

func digest(s string) string {
	d := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(d[:])
}

func (s sessions) put(g grant, kind string, ttl int64) string {
	token := rand.Text()
	g.Kind = kind
	g.Expires = time.Now().Unix() + ttl
	s[digest(token)] = g
	return token
}

func (g grant) claims() object {
	c := object{"sub": digest(strings.ToLower(g.User.Email))[:24], "given_name": g.User.Given, "family_name": g.User.Family, "name": strings.TrimSpace(g.User.Given + " " + g.User.Family)}
	if slices.Contains(strings.Fields(g.Scope), "email") {
		c["email"] = g.User.Email
		c["email_verified"] = true
	}
	return c
}

func (p OIDC) Handle(r *http.Request, path string) (Reply, error) {
	if !OIDCRoute(r.Method, path) {
		return failure("invalid_request"), nil
	}
	if path == "/.well-known/openid-configuration" {
		return p.discovery(), nil
	}
	v, err := parameters(r)
	if err != nil {
		return failure("invalid_request"), nil
	}
	if path == authPath {
		return p.authorize(r, v)
	}
	if path == "/device" && r.Method == "GET" {
		return loginPage(v, true)
	}
	var keys *mockjwt.Keys
	if path == "/oauth2/v3/certs" || path == "/token" {
		keys, err = p.Keys()
		if err != nil {
			return Reply{}, err
		}
		if path == "/oauth2/v3/certs" {
			return jsonReply(200, keys.JWKS()), nil
		}
	}
	return p.transact(func(s sessions) (Reply, error) {
		switch path {
		case "/token":
			return p.exchange(keys, s, v)
		case "/revoke":
			if v.Get("token") == "" {
				return failure("invalid_request"), nil
			}
			k := digest(v.Get("token"))
			if g := s[k]; g.Issuer == p.Issuer && (g.Kind == "access" || g.Kind == "refresh") && (v.Get("client_id") == "" || g.Client == v.Get("client_id")) {
				delete(s, k)
			}
			return respond(200, "text/plain", nil), nil
		case "/v1/userinfo":
			scheme, token, _ := strings.Cut(r.Header.Get("Authorization"), " ")
			if token == "" && r.Method == "POST" {
				scheme, token = "Bearer", v.Get("access_token")
			}
			if g := s[digest(token)]; strings.EqualFold(scheme, "Bearer") && g.Kind == "access" && g.Issuer == p.Issuer {
				return jsonReply(200, g.claims()), nil
			}
			out := jsonReply(401, object{"error": "invalid_token"})
			out.Header.Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			return out, nil
		case "/device/code":
			return p.deviceCode(s, v), nil
		case "/device":
			return p.approveDevice(s, v), nil
		}
		return failure("invalid_request"), nil
	})
}

// One project transaction makes code consumption and token issuance atomic.
// Purge expired entries on each access, including after a process restart.
func (p OIDC) transact(fn func(sessions) (Reply, error)) (Reply, error) {
	var out Reply
	err := p.Update(func(tx models.DynamicState) error {
		old, err := tx.Get(sessionContext, "sessions")
		if err != nil {
			return err
		}
		s := sessions{}
		if old != nil {
			if err = json.Unmarshal([]byte(*old), &s); err != nil || s == nil {
				return errors.New("invalid mock sessions")
			}
		}
		now := time.Now().Unix()
		for key, g := range s {
			if g.Expires <= now {
				delete(s, key)
			}
		}
		out, err = fn(s)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(s)
		if err != nil {
			return err
		}
		if len(raw) > 1<<20 {
			return errors.New("mock session limit exceeded")
		}
		if old != nil && *old == string(raw) || old == nil && len(s) == 0 {
			return nil
		}
		if len(s) == 0 {
			return tx.Delete(sessionContext, "sessions")
		}
		return tx.Set(sessionContext, "sessions", string(raw))
	})
	return out, err
}

var verifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func (p OIDC) exchange(keys *mockjwt.Keys, s sessions, v url.Values) (Reply, error) {
	kind, field := "", ""
	switch v.Get("grant_type") {
	case "authorization_code":
		kind, field = "code", "code"
	case "refresh_token":
		kind, field = "refresh", "refresh_token"
	case deviceGrant:
		kind, field = "device", "device_code"
	default:
		return failure("unsupported_grant_type"), nil
	}
	key := digest(v.Get(field))
	g := s[key]
	if g.Kind != kind || g.Issuer != p.Issuer || g.Client == "" || g.Client != v.Get("client_id") {
		return failure("invalid_grant"), nil
	}
	if kind == "code" {
		verifier := v.Get("code_verifier")
		if g.Redirect != v.Get("redirect_uri") || g.Challenge != "" && (!verifierPattern.MatchString(verifier) || digest(verifier) != g.Challenge) {
			return failure("invalid_grant"), nil
		}
	}
	if kind == "device" {
		if g.Denied {
			delete(s, key)
			return failure("access_denied"), nil
		}
		if g.User.Email == "" {
			return failure("authorization_pending"), nil
		}
	}
	if kind != "refresh" {
		delete(s, key)
	}
	g.Challenge, g.Redirect, g.UserCode = "", "", ""
	claims := g.claims()
	now := time.Now().Unix()
	claims["aud"], claims["iss"], claims["iat"], claims["exp"] = g.Client, p.Issuer, now, now+3600
	if g.Nonce != "" {
		claims["nonce"] = g.Nonce
	}
	id, err := keys.Sign("RS256", claims)
	if err != nil {
		return Reply{}, err
	}
	payload := object{"id_token": id, "access_token": s.put(g, "access", 3600), "token_type": "Bearer", "expires_in": 3600, "scope": g.Scope}
	if kind != "refresh" && slices.Contains(strings.Fields(g.Scope), "offline_access") {
		payload["refresh_token"] = s.put(g, "refresh", 86400)
	}
	return jsonReply(200, payload), nil
}
