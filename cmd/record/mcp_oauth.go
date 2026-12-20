package main

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const mcpOAuthPrefix = "sm_mcp_"

type mcpOAuth struct {
	clients map[string]string
	mu      sync.Mutex
	grants  map[string]mcpGrant
}
type mcpGrant struct {
	client, redirect, challenge, state, session string
	expires                                     time.Time
}

var mcpClientID = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,100}$`)
var mcpVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func (o *mcpOAuth) register(raw string) error {
	id, redirect, _ := strings.Cut(raw, "=")
	u, err := url.Parse(redirect)
	if err != nil || !mcpClientID.MatchString(id) || o.clients[id] != "" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(redirect, "?#\\") || !(u.Scheme == "https" || u.Scheme == "http" && localMCPHost(u.Hostname())) {
		return errors.New("expected unique client_id=HTTPS_redirect_uri without query or fragment (loopback HTTP allowed)")
	}
	if o.clients == nil {
		o.clients = map[string]string{}
	}
	o.clients[id] = redirect
	return nil
}

// Keep browser attempts, one-use codes and delegated API sessions in separate
// namespaces. No credentials are persisted or included in redirects.
func (o *mcpOAuth) put(prefix string, g mcpGrant, ttl time.Duration) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.grants == nil {
		o.grants = map[string]mcpGrant{}
	}
	if len(o.grants) >= 4096 {
		return ""
	}
	key := prefix + rand.Text()
	g.expires = time.Now().Add(ttl)
	o.grants[key] = g
	time.AfterFunc(ttl, func() { o.mu.Lock(); delete(o.grants, key); o.mu.Unlock() })
	return key
}
func (o *mcpOAuth) get(key string, consume bool) (mcpGrant, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	g, ok := o.grants[key]
	if consume || !time.Now().Before(g.expires) {
		delete(o.grants, key)
	}
	return g, ok && time.Now().Before(g.expires)
}

func mcpOAuthJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
func mcpOAuthError(w http.ResponseWriter, reason string) {
	mcpOAuthJSON(w, 400, map[string]string{"error": reason})
}
func (s *remoteMCP) serveOAuth(w http.ResponseWriter, r *http.Request) bool {
	base := s.public.String()
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
	switch r.Method + " " + r.URL.Path {
	case "GET /.well-known/oauth-protected-resource/mcp", "GET /.well-known/oauth-protected-resource":
		mcpOAuthJSON(w, 200, map[string]any{"resource": base + "/mcp", "authorization_servers": []string{base}, "scopes_supported": []string{"mcp"}, "bearer_methods_supported": []string{"header"}})
	case "GET /.well-known/oauth-authorization-server":
		mcpOAuthJSON(w, 200, map[string]any{"issuer": base, "authorization_endpoint": base + "/oauth/authorize", "token_endpoint": base + "/oauth/token", "response_types_supported": []string{"code"}, "grant_types_supported": []string{"authorization_code"}, "code_challenge_methods_supported": []string{"S256"}, "token_endpoint_auth_methods_supported": []string{"none"}, "scopes_supported": []string{"mcp"}})
	case "GET /oauth/authorize":
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || !uniqueMCPParams(q) {
			mcpOAuthError(w, "invalid_request")
			return true
		}
		s.authorizeMCP(w, q)
	case "POST /oauth/authorize", "POST /oauth/token":
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.URL.RawQuery != "" || r.ParseForm() != nil || !uniqueMCPParams(r.PostForm) {
			mcpOAuthError(w, "invalid_request")
			return true
		}
		if r.URL.Path == "/oauth/token" {
			s.exchangeMCP(w, r.PostForm)
		} else {
			s.consentMCP(w, r)
		}
	default:
		return false
	}
	return true
}
func uniqueMCPParams(q url.Values) bool {
	for _, vv := range q {
		if len(vv) != 1 {
			return false
		}
	}
	return true
}

var mcpConsent = template.Must(template.New("consent").Parse(`<!doctype html><html lang="ru"><meta charset="utf-8"><title>Доступ к SuperMock MCP</title>
<main><h1>Вход в SuperMock</h1><p>Приложение <strong>{{.Client}}</strong> запрашивает доступ к вашим проектам через MCP на 15 минут.</p>
<p>{{if .ReadOnly}}Разрешено только чтение.{{else}}Разрешены чтение, изменение и удаление доступных вам данных.{{end}}</p>
<p>Возврат в приложение по адресу <code>{{.Redirect}}</code></p>
<form method="post" action="/oauth/authorize">
<input type="hidden" name="attempt" value="{{.Attempt}}">
<p><label>Пользователь <input name="user" autocomplete="username" required></label></p>
<p><label>Пароль <input type="password" name="password" autocomplete="current-password" required></label></p>
<button name="decision" value="allow">Войти и разрешить</button>
<button name="decision" value="deny" formnovalidate>Отказать</button></form></main></html>`))

func (s *remoteMCP) authorizeMCP(w http.ResponseWriter, q url.Values) {
	g := mcpGrant{client: q.Get("client_id"), redirect: q.Get("redirect_uri"), challenge: q.Get("code_challenge"), state: q.Get("state")}
	if g.redirect == "" || s.oauth.clients[g.client] != g.redirect || q.Get("response_type") != "code" || q.Get("resource") != s.public.String()+"/mcp" || q.Get("code_challenge_method") != "S256" || !cliLoginToken.MatchString(g.challenge) || len(g.state) > 1024 || q.Get("scope") != "" && q.Get("scope") != "mcp" {
		mcpOAuthError(w, "invalid_request")
		return
	}
	attempt := s.oauth.put("attempt_", g, 5*time.Minute)
	if attempt == "" {
		http.Error(w, "busy", 503)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "sm_consent", Value: attempt, Path: "/oauth/authorize", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.public.Scheme == "https", MaxAge: 300})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = mcpConsent.Execute(w, map[string]any{"Client": g.client, "Redirect": g.redirect, "Attempt": attempt, "ReadOnly": s.readOnly})
}
func (s *remoteMCP) consentMCP(w http.ResponseWriter, r *http.Request) {
	p := r.PostForm
	cookie, err := r.Cookie("sm_consent")
	if err != nil || r.Header.Get("Origin") != s.public.String() || !strings.HasPrefix(cookie.Value, "attempt_") || cookie.Value != p.Get("attempt") {
		http.Error(w, "invalid consent", 403)
		return
	}
	g, ok := s.oauth.get(cookie.Value, true)
	if !ok {
		mcpOAuthError(w, "invalid_request")
		return
	}
	result := url.Values{"iss": {s.public.String()}}
	if g.state != "" {
		result.Set("state", g.state)
	}
	switch p.Get("decision") {
	case "allow":
		_, session, err := loginWithPassword(r.Context(), strings.TrimSuffix(s.api, "/api/v1"), p.Get("user"), p.Get("password"))
		if err != nil {
			http.Error(w, "sign-in failed, restart authorization", 401)
			return
		}
		g.session = session
		code := s.oauth.put("code_", g, time.Minute)
		if code == "" {
			http.Error(w, "busy", 503)
			return
		}
		result.Set("code", code)
	case "deny":
		result.Set("error", "access_denied")
	default:
		mcpOAuthError(w, "invalid_request")
		return
	}
	http.Redirect(w, r, g.redirect+"?"+result.Encode(), http.StatusSeeOther)
}
func (s *remoteMCP) exchangeMCP(w http.ResponseWriter, p url.Values) {
	code, verifier := p.Get("code"), p.Get("code_verifier")
	if !strings.HasPrefix(code, "code_") || p.Get("grant_type") != "authorization_code" || p.Get("resource") != s.public.String()+"/mcp" || !mcpVerifier.MatchString(verifier) {
		mcpOAuthError(w, "invalid_request")
		return
	}
	g, ok := s.oauth.get(code, true)
	hash := sha256.Sum256([]byte(verifier))
	if !ok || g.client != p.Get("client_id") || g.redirect != p.Get("redirect_uri") || g.challenge != base64.RawURLEncoding.EncodeToString(hash[:]) {
		mcpOAuthError(w, "invalid_grant")
		return
	}
	token := s.oauth.put(mcpOAuthPrefix, mcpGrant{session: g.session}, 15*time.Minute)
	if token == "" {
		http.Error(w, "busy", 503)
		return
	}
	mcpOAuthJSON(w, 200, map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": 900, "scope": "mcp"})
}
