package main

import (
	"encoding/json"
	"fmt"
	"golang.org/x/oauth2"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestMCPRemoteOAuth(t *testing.T) {
	const redirect = "http://127.0.0.1:3123/callback"
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/login":
			var creds map[string]string
			if json.NewDecoder(r.Body).Decode(&creds) != nil || creds["user"] != "zoe" || creds["pwd"] != "pass" {
				w.WriteHeader(401)
				return
			}
		case "/api/v1/validate-token":
			if r.Header.Get("Authorization") != "Bearer internal-only" {
				t.Error("unexpected login token")
				w.WriteHeader(401)
				return
			}
		default:
			t.Error(r.URL)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `{"id":10,"user":"zoe","role":"user","accessToken":"internal-only"}`)
	}))
	defer api.Close()
	s, base := remoteServer(t, api.URL, "--oauth-client", "desktop="+redirect, "--read-only")
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req := func(path string, p url.Values, status int) (string, *http.Response) {
		t.Helper()
		method := "GET"
		if p != nil {
			method = "POST"
		}
		r, err := http.NewRequest(method, base+path, strings.NewReader(p.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		if p != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.Header.Set("Origin", base)
		}
		resp, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if strings.Contains(string(data)+resp.Header.Get("Location"), "internal-only") || resp.StatusCode != status {
			t.Fatal(path, resp.Status, string(data))
		}
		return string(data), resp
	}
	_, challenge := req("/mcp", nil, 401)
	if !strings.Contains(challenge.Header.Get("WWW-Authenticate"), base+"/.well-known/oauth-protected-resource/mcp") {
		t.Fatal(challenge.Header)
	}
	for path, field := range map[string]string{"/.well-known/oauth-protected-resource/mcp": base + "/mcp", "/.well-known/oauth-authorization-server": "S256"} {
		if data, _ := req(path, nil, 200); !strings.Contains(data, field) {
			t.Error(data)
		}
	}
	verifier := oauth2.GenerateVerifier()
	q := url.Values{"response_type": {"code"}, "redirect_uri": {redirect}, "client_id": {"desktop"}, "resource": {base + "/mcp"}, "code_challenge_method": {"S256"}, "code_challenge": {oauth2.S256ChallengeFromVerifier(verifier)}, "state": {"client state"}}
	for k, v := range map[string]string{"resource": "https://other.example", "redirect_uri": redirect + "/invalid", "code_challenge_method": "plain", "client_id": "unknown", "scope": "admin"} {
		old := q.Get(k)
		q.Set(k, v)
		req("/oauth/authorize?"+q.Encode(), nil, 400)
		q.Set(k, old)
	}
	req("/oauth/authorize?"+q.Encode()+"&state=two", nil, 400)
	authorize := func(decision, pwd string, status int) string {
		t.Helper()
		html, res := req("/oauth/authorize?"+q.Encode(), nil, 200)
		if !strings.Contains(html, redirect) || !strings.Contains(html, "только чтение") || len(res.Cookies()) != 1 {
			t.Fatal(html)
		}
		attempt := res.Cookies()[0].Value
		p := url.Values{"user": {"zoe"}, "password": {pwd}, "attempt": {"wrong"}, "decision": {decision}}
		req("/oauth/authorize", p, 403)
		p.Set("attempt", attempt)
		_, r := req("/oauth/authorize", p, status)
		req("/oauth/authorize", p, 400)
		if status != 303 {
			return ""
		}
		u, err := r.Location()
		if err != nil || !strings.HasPrefix(u.String(), redirect+"?") || u.Query().Get("state") != "client state" || u.Query().Get("iss") != base {
			t.Fatal(r.Header)
		}
		if decision == "deny" && u.Query().Get("error") != "access_denied" {
			t.Fatal(u)
		}
		return u.Query().Get("code")
	}
	if authorize("deny", "", 303) != "" {
		t.Fatal("issued code on denial")
	}
	authorize("allow", "wrong", 401)
	p := url.Values{"grant_type": {"authorization_code"}, "code": {authorize("allow", "pass", 303)}, "code_verifier": {oauth2.GenerateVerifier()}, "redirect_uri": {redirect}, "client_id": {"desktop"}, "resource": {base + "/mcp"}}
	req("/oauth/token", p, 400)
	p.Set("code_verifier", verifier)
	req("/oauth/token", p, 400)
	p.Set("code", authorize("allow", "pass", 303))
	p.Set("resource", base+"/api/v1")
	req("/oauth/token", p, 400)
	p.Set("resource", base+"/mcp")
	data, _ := req("/oauth/token", p, 200)
	req("/oauth/token", p, 400)
	var token struct {
		Value string `json:"access_token"`
	}
	if json.Unmarshal([]byte(data), &token) != nil || !strings.HasPrefix(token.Value, mcpOAuthPrefix) {
		t.Fatal(data)
	}
	session := connectRemote(t, base, token.Value)
	if !strings.Contains(session.call("who_am_i", map[string]any{}, false), "zoe") {
		t.Fatal("wrong account")
	}
	s.oauth.mu.Lock()
	g := s.oauth.grants[token.Value]
	g.expires = time.Now().Add(-time.Minute)
	s.oauth.grants[token.Value] = g
	s.oauth.mu.Unlock()
	if _, err := session.ListTools(session.ctx, nil); err == nil {
		t.Fatal("expired token accepted")
	}
}
func TestMCPRemoteOAuthRegistration(t *testing.T) {
	for _, arg := range []string{"bad", "a=http://external.example", "a=https://example.org/a?b", "a=https://user@example.org/cb", "a=javascript:alert(1)"} {
		if _, _, err := remoteMCPConfig([]string{"--oauth-client", arg}, io.Discard); err == nil {
			t.Fatal(arg)
		}
	}
}
