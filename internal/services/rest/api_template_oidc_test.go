package rest

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const signInPath = "/o/oauth2/v2/auth"

var interactionInput = regexp.MustCompile(`name="interaction" value="([^"]+)"`)

func (c builtinClient) loginURL(link string, deny bool) string {
	c.t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		c.t.Fatal(err)
	}
	page := c.send("GET", u.RequestURI(), "", nil, 200)
	field := interactionInput.FindStringSubmatch(page.Body.String())
	if len(field) != 2 || !strings.Contains(page.Body.String(), "TEST ONLY") || strings.Contains(page.Body.String(), `type="password"`) {
		c.t.Fatalf("login form: %.150s", page.Body.String())
	}
	v := url.Values{"interaction": {field[1]}, "email": {"alex@example.org"}, "given_name": {"Alex"}, "family_name": {"White"}, "redirect_uri": {"https://unexpected.example"}}
	if deny {
		v.Set("decision", "deny")
	}
	next := c.form(signInPath, v, 303)
	c.form(signInPath, v, 400)
	return next.Header().Get("Location")
}
func (c builtinClient) form(path string, v url.Values, want int) *httptest.ResponseRecorder {
	c.t.Helper()
	return c.send("POST", path, v.Encode(), map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, want)
}

func TestBuiltinOIDCClient(t *testing.T) {
	local := newBuiltinClient(t, "google-sign-in")
	server := httptest.NewServer(local.api)
	defer server.Close()
	ctx := context.Background()
	provider, err := oidc.NewProvider(ctx, server.URL)
	if err != nil {
		t.Fatal(err)
	}
	cfg := oauth2.Config{Endpoint: provider.Endpoint(), ClientID: "local", ClientSecret: "fake", Scopes: []string{"openid", "email", "profile", "offline_access"}, RedirectURL: "http://localhost:8172/callback?ref=test"}
	verifier := oauth2.GenerateVerifier()
	link := cfg.AuthCodeURL("abc & 123", oauth2.S256ChallengeOption(verifier), oidc.Nonce("nonce-1"))
	// Keep the server host stable throughout the browser and token flows.
	browser := server.Client()
	browser.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := browser.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	field := interactionInput.FindSubmatch(data)
	if err != nil || len(field) != 2 {
		t.Fatal(err, string(data))
	}
	resp, err = browser.PostForm(cfg.Endpoint.AuthURL, url.Values{"interaction": {string(field[1])}, "email": {"alex@example.org"}, "given_name": {"Alex"}, "family_name": {"White"}})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	target, err := resp.Location()
	if err != nil || resp.StatusCode != 303 || target.Query().Get("ref") != "test" || target.Query().Get("state") != "abc & 123" {
		t.Fatal(resp.StatusCode, target, err)
	}
	code := target.Query().Get("code")
	if _, err = cfg.Exchange(ctx, code, oauth2.VerifierOption(oauth2.GenerateVerifier())); err == nil {
		t.Fatal("accepted bad PKCE verifier")
	}
	tokens, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil || tokens.AccessToken == "" || tokens.RefreshToken == "" {
		t.Fatal(err)
	}
	if _, err = cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier)); err == nil {
		t.Fatal("code reuse")
	}
	raw, _ := tokens.Extra("id_token").(string)
	id, err := provider.Verifier(&oidc.Config{ClientID: "local"}).Verify(ctx, raw)
	if err != nil || id.Nonce != "nonce-1" || id.Issuer != server.URL || id.Subject == "" {
		t.Fatal(err, id)
	}
	var claims struct{ Email, Name string }
	if err = id.Claims(&claims); err != nil || claims.Name != "Alex White" || claims.Email != "alex@example.org" {
		t.Fatal(claims, err)
	}
	info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(tokens))
	if err != nil || info.Subject != id.Subject || info.Email != claims.Email {
		t.Fatal(err, info)
	}
	renewed, err := cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: tokens.RefreshToken}).Token()
	if err != nil || renewed.AccessToken == tokens.AccessToken {
		t.Fatal(err)
	}
	for _, token := range []string{tokens.AccessToken, tokens.RefreshToken} {
		r, err := browser.PostForm(server.URL+"/revoke", url.Values{"token": {token}})
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Fatal(r.StatusCode)
		}
	}
	if _, err = provider.UserInfo(ctx, oauth2.StaticTokenSource(tokens)); err == nil {
		t.Fatal("revoked access token")
	}
	if _, err = cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: tokens.RefreshToken}).Token(); err == nil {
		t.Fatal("revoked refresh token")
	}
}

func TestBuiltinOIDCGrants(t *testing.T) {
	c := newBuiltinClient(t, "google-sign-in")
	const redirect = "https://example.org/callback"
	values := url.Values{"response_type": {"code"}, "client_id": {"test"}, "redirect_uri": {redirect}, "state": {"xyz"}, "scope": {"openid"}}
	link := signInPath + "?" + values.Encode()
	rejected, err := url.Parse(c.loginURL(link, true))
	if err != nil || rejected.Query().Get("error") != "access_denied" || rejected.Query().Has("code") {
		t.Fatal(rejected, err)
	}
	target, err := url.Parse(c.loginURL(link, false))
	if err != nil || target.Host != "example.org" || target.Query().Get("state") != "xyz" {
		t.Fatal(target, err)
	}
	exchange := url.Values{"grant_type": {"authorization_code"}, "client_id": {"wrong"}, "redirect_uri": {redirect}, "code": {target.Query().Get("code")}}
	c.form("/token", exchange, 400)
	exchange.Set("client_id", "test")
	exchange.Set("redirect_uri", "https://wrong.example.org")
	c.form("/token", exchange, 400)
	exchange.Set("redirect_uri", redirect)
	newBuiltinClient(t, "google-sign-in").form("/token", exchange, 400)
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			req := httptest.NewRequest("POST", "/token", strings.NewReader(exchange.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			c.api.ServeHTTP(w, req)
			results <- w
		}()
	}
	first, second := <-results, <-results
	if second.Code == 200 {
		first, second = second, first
	}
	if first.Code != 200 || second.Code != 400 || !strings.Contains(second.Body.String(), "invalid_grant") {
		t.Fatal(first.Code, second.Code)
	}
	var tokens map[string]any
	if json.Unmarshal(first.Body.Bytes(), &tokens) != nil || tokens["refresh_token"] != nil {
		t.Fatal("invalid tokens")
	}
	header := map[string]string{"Authorization": "Bearer " + tokens["access_token"].(string)}
	info := c.send("GET", "/v1/userinfo", "", header, 200)
	if strings.Contains(info.Body.String(), "email") || info.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(info.Body.String(), info.Header())
	}
	for _, raw := range []string{"javascript:alert(1)", "//other.example/", "https://user@host/cb", "https://test/cb#fragment", "https://test/cb?code=preexisting"} {
		values.Set("redirect_uri", raw)
		c.send("GET", signInPath+"?"+values.Encode(), "", nil, 400)
	}
}

func TestBuiltinOIDCDevice(t *testing.T) {
	c := newBuiltinClient(t, "google-sign-in")
	for _, deny := range []bool{false, true} {
		first := c.form("/device/code", url.Values{"client_id": {"cli"}, "scope": {"openid email"}}, 200)
		var grant map[string]any
		if json.Unmarshal(first.Body.Bytes(), &grant) != nil {
			t.Fatal(first.Body.String())
		}
		code := grant["user_code"].(string)
		poll := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}, "client_id": {"cli"}, "device_code": {grant["device_code"].(string)}}
		if !strings.Contains(c.form("/token", poll, 400).Body.String(), "authorization_pending") {
			t.Fatal("expected pending")
		}
		page := c.send("GET", "/device?user_code="+code, "", nil, 200)
		if !strings.Contains(page.Body.String(), code) {
			t.Fatal("device code missing")
		}
		approve := url.Values{"user_code": {code}, "email": {"device@example.org"}}
		if deny {
			approve.Set("decision", "deny")
		}
		c.form("/device", approve, 200)
		c.form("/device", approve, 400)
		if deny {
			if !strings.Contains(c.form("/token", poll, 400).Body.String(), "access_denied") {
				t.Fatal("not denied")
			}
		} else if !strings.Contains(c.form("/token", poll, 200).Body.String(), "access_token") {
			t.Fatal("not approved")
		}
		c.form("/token", poll, 400)
	}
}

func TestOIDCInvalidMapping(t *testing.T) {
	for _, res := range []string{
		`{"body":"x","transformers":["supermock-oidc"]}`,
		`{"transformers":["supermock-oidc","response-template"]}`,
		`{"transformers":["supermock-oidc","supermock-oidc"]}`,
	} {
		raw := `{"mappings":[{"request":{"method":"POST","urlPath":"/token"},"response":` + res + `}]}`
		if _, err := NewPlayback([]byte(raw)); err == nil {
			t.Fatal(raw)
		}
	}
	item, err := lookupAPITemplate(context.Background(), nil, "builtin.google-sign-in")
	if err != nil {
		t.Fatal(err)
	}
	stubs, err := compileAPITemplate(context.Background(), &item)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stubs {
		mapping, err := mappingFromStub(s)
		if err != nil {
			t.Fatal(err)
		}
		again, err := mapping.stub(1)
		if err != nil || again.Type != identityType || again.ResponseBody != oidcTransformer {
			t.Fatal(again, err)
		}
	}
}

func TestBuiltinOIDCInputValidation(t *testing.T) {
	c := newBuiltinClient(t, "google-sign-in")
	link := signInPath + "?client_id=demo&redirect_uri=http%3A%2F%2Flocalhost%2Fcb&response_type=code"
	c.send("GET", link+"&code_challenge_method=plain&code_challenge=short", "", nil, 400)
	c.send("GET", link+"&client_id=another", "", nil, 400)
	c.form("/token", url.Values{"client_id": {"demo"}, "grant_type": {"password"}}, 400)
	c.send("GET", "/v1/userinfo", "", nil, 401)
	c.form("/token", url.Values{"grant_type": {"authorization_code"}, "code": {strings.Repeat("x", 66000)}}, 400)
	page := c.send("GET", link, "", nil, 200)
	code := interactionInput.FindStringSubmatch(page.Body.String())[1]
	c.form(signInPath, url.Values{"email": {"bad address"}, "interaction": {code}}, 400)
	c.form(signInPath, url.Values{"email": {"mock@example.org"}, "interaction": {code}}, 303)
}
