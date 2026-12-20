package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"SuperStub/internal/domain/models"
	"golang.org/x/oauth2"
)

type cliSSO struct {
	AuthorizationURL string `json:"authorizationUrl"`
	State            string `json:"state"`
	Verifier         string `json:"verifier"`
	address          string
	complete         func(context.Context, string) (cliIdentity, error)
	// The response is held in memory while redirecting away from the code URL.
	returned bool
	code     string
}

var cliLoginToken = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func startCLISSO(ctx context.Context, endpoint string) (*cliSSO, error) {
	var s cliSSO
	if err := postLogin(ctx, managementHTTPClient(), endpoint, "/sso/cli/start", map[string]string{}, &s); err != nil {
		return nil, err
	}
	if !s.valid() {
		return nil, errors.New("invalid SuperMock SSO authorization request")
	}
	return &s, nil
}

func (s *cliSSO) valid() bool {
	u, err := url.Parse(s.AuthorizationURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(s.AuthorizationURL, "#\\") ||
		!cliLoginToken.MatchString(s.State) || !cliLoginToken.MatchString(s.Verifier) || strings.Contains(s.AuthorizationURL, s.Verifier) {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["redirect_uri"]) != 1 || len(q["client_id"]) != 1 || q.Get("client_id") == "" || len(q["nonce"]) != 1 || !cliLoginToken.MatchString(q.Get("nonce")) {
		return false
	}
	for key, want := range map[string]string{"state": s.State, "response_type": "code", "code_challenge_method": "S256", "code_challenge": oauth2.S256ChallengeFromVerifier(s.Verifier)} {
		if len(q[key]) != 1 || q.Get(key) != want {
			return false
		}
	}
	addr, ok := models.CLICallbackAddress(q.Get("redirect_uri"))
	s.address = addr
	return ok
}

// The browser can deliver a single response with the expected state. No
// provider text, code or verifier is echoed back to the page or terminal.
func (b *browserLogin) ssoCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	s := b.sso
	q, err := url.ParseQuery(r.URL.RawQuery)
	denied := len(q["error"]) == 1 && q.Get("error") != "" && !q.Has("code")
	success := len(q["code"]) == 1 && q.Get("code") != "" && !q.Has("error")
	if r.Method != "GET" || err != nil || len(q["state"]) != 1 || q.Get("state") != s.State || !denied && !success || len(q.Get("code")) > 8192 {
		http.Error(w, "invalid sign-in response", http.StatusBadRequest)
		return
	}
	if !b.mu.TryLock() {
		http.Error(w, "sign-in in progress", http.StatusConflict)
		return
	}
	defer b.mu.Unlock()
	if b.finished || s.returned {
		http.Error(w, "login closed", http.StatusGone)
		return
	}
	s.code, s.returned = q.Get("code"), true
	http.Redirect(w, r, b.path+"/finish", http.StatusSeeOther)
}

func (b *browserLogin) finishSSO(w http.ResponseWriter, r *http.Request) {
	if !b.mu.TryLock() {
		http.Error(w, "sign-in in progress", http.StatusConflict)
		return
	}
	defer b.mu.Unlock()
	if b.finished || !b.sso.returned {
		http.Error(w, "login unavailable", http.StatusGone)
		return
	}
	b.finished = true
	page := browserPage{Endpoint: b.endpoint, Title: "Sign-in cancelled", Message: "Your previous CLI settings are unchanged."}
	result := loginResult{err: errors.New("SSO sign-in cancelled")}
	if b.sso.code != "" {
		result.account, result.err = b.sso.complete(r.Context(), b.sso.code)
		if result.err == nil {
			page.Title, page.Message = "Signed in", "The CLI is connected as "+result.account.Username+"."
		} else {
			page.Title, page.Message = "Sign-in failed", "Check the terminal for details and start a new sign-in."
		}
	}
	b.sso.code, b.sso.Verifier = "", ""
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = loginPage.Execute(w, page)
	b.done <- result
}
