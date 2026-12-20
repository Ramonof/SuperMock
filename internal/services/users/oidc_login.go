package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gorilla/mux"
	"golang.org/x/oauth2"
)

type loginStore interface {
	StartOIDCLogin(context.Context, models.OIDCLogin) error
	ConsumeOIDCLogin(context.Context, models.OIDCLogin) (string, error)
	UserByOIDC(context.Context, string, string) (models.User, int64, error)
}

type singleSignOn struct {
	samlEnabled    bool
	store          loginStore
	settings       models.OIDCLogin
	secret, origin string
	cliCallback    string
	client         *http.Client
	mu             sync.Mutex
	provider       *oidc.Provider
	retryAt        time.Time
}

func RegisterSSO(router *mux.Router, store loginStore) {
	settings := models.OIDCLogin{Issuer: os.Getenv("SUPERMOCK_OIDC_ISSUER"), ClientID: os.Getenv("SUPERMOCK_OIDC_CLIENT_ID"), RedirectURI: os.Getenv("SUPERMOCK_OIDC_REDIRECT_URI")}
	s := &singleSignOn{store: store, settings: settings, cliCallback: os.Getenv("SUPERMOCK_OIDC_CLI_REDIRECT_URI"), secret: os.Getenv("SUPERMOCK_OIDC_CLIENT_SECRET"),
		client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	s.samlEnabled = registerSAML(router, store)
	s.register(router)
}

func (s *singleSignOn) register(router *mux.Router) {
	callback, err := url.Parse(s.settings.RedirectURI)
	if err == nil && callback.Hostname() != "" && callback.User == nil && callback.EscapedPath() == "/login" &&
		!strings.ContainsAny(s.settings.RedirectURI, "?#\\") && models.ValidIssuer(s.settings.Issuer) &&
		strings.TrimSpace(s.settings.ClientID) != "" && strings.TrimSpace(s.secret) != "" {
		loopback := callback.Hostname() == "localhost" || callback.Hostname() == "127.0.0.1" || callback.Hostname() == "::1"
		if callback.Scheme == "https" || callback.Scheme == "http" && loopback {
			s.origin = callback.Scheme + "://" + callback.Host
		}
	}
	router.HandleFunc("/api/v1/sso", s.handle).Methods("GET", "OPTIONS")
	router.HandleFunc("/api/v1/sso/{action:start|complete}", s.handle).Methods("POST", "OPTIONS")
	if _, valid := models.CLICallbackAddress(s.cliCallback); valid && s.origin != "" {
		router.HandleFunc("/api/v1/sso/{channel:cli}/{action:start|complete}", s.handle).Methods("POST")
	}
}

func (s *singleSignOn) handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	if r.Method == http.MethodGet {
		settings := map[string]bool{"enabled": s.origin != ""}
		if s.samlEnabled {
			settings["saml"] = true
		}
		_ = json.NewEncoder(w).Encode(settings)
		return
	}
	if s.origin == "" {
		http.NotFound(w, r)
		return
	}
	login := s.settings
	if mux.Vars(r)["channel"] == "cli" {
		// Only the CLI talks to these endpoints. The browser visits the provider
		// and the loopback listener, never the server's CLI exchange endpoint.
		if len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "unexpected login origin", 403)
			return
		}
		login.RedirectURI = s.cliCallback
	} else if origin := r.Header.Get("Origin"); origin != "" && origin != s.origin {
		http.Error(w, "unexpected login origin", 403)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	ctx = oidc.ClientContext(ctx, s.client)
	if mux.Vars(r)["action"] == "start" {
		s.start(ctx, w, login)
		return
	}
	s.complete(ctx, w, r, login)
}

// Discovery is lazy so a provider outage cannot disable password login.
// The issuer comes exclusively from server configuration.
func (s *singleSignOn) discover(ctx context.Context) (*oidc.Provider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.provider != nil {
		return s.provider, nil
	}
	if time.Now().Before(s.retryAt) {
		return nil, errors.New("provider unavailable")
	}
	p, err := oidc.NewProvider(ctx, s.settings.Issuer)
	if err == nil {
		var metadata struct {
			Keys string `json:"jwks_uri"`
		}
		err = p.Claims(&metadata)
		for _, endpoint := range []string{p.Endpoint().AuthURL, p.Endpoint().TokenURL, metadata.Keys} {
			u, e := url.Parse(endpoint)
			if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
				err = errors.New("invalid provider endpoint")
			}
		}
	}
	if err != nil {
		if ctx.Err() == nil {
			s.retryAt = time.Now().Add(15 * time.Second)
		}
		return nil, err
	}
	s.provider = p
	return p, nil
}

func (s *singleSignOn) oauth(provider *oidc.Provider, login models.OIDCLogin) *oauth2.Config {
	return &oauth2.Config{Endpoint: provider.Endpoint(), ClientID: login.ClientID, ClientSecret: s.secret,
		RedirectURL: login.RedirectURI, Scopes: []string{oidc.ScopeOpenID}}
}

func (s *singleSignOn) start(ctx context.Context, w http.ResponseWriter, login models.OIDCLogin) {
	provider, err := s.discover(ctx)
	if err != nil {
		http.Error(w, "identity provider unavailable", 503)
		return
	}
	verifier := oauth2.GenerateVerifier()
	login.Challenge = oauth2.S256ChallengeFromVerifier(verifier)
	login.State, login.Nonce = oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	if err = s.store.StartOIDCLogin(ctx, login); err != nil {
		if errors.Is(err, storage.ErrConflict) {
			http.Error(w, "too many pending sign-ins", 429)
			return
		}
		http.Error(w, "could not start sign-in", 503)
		return
	}
	location := s.oauth(provider, login).AuthCodeURL(login.State, oidc.Nonce(login.Nonce), oauth2.S256ChallengeOption(verifier))
	_ = json.NewEncoder(w).Encode(map[string]string{"authorizationUrl": location, "state": login.State, "verifier": verifier})
}

var loginToken = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)

func (s *singleSignOn) complete(ctx context.Context, w http.ResponseWriter, r *http.Request, login models.OIDCLogin) {
	var input struct{ Code, State, Verifier string }
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.Code == "" || !loginToken.MatchString(input.State) || !loginToken.MatchString(input.Verifier) {
		http.Error(w, "invalid sign-in response", 400)
		return
	}
	login.State, login.Challenge = input.State, oauth2.S256ChallengeFromVerifier(input.Verifier)
	nonce, err := s.store.ConsumeOIDCLogin(ctx, login)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "invalid or expired sign-in", 401)
		return
	}
	if err != nil {
		http.Error(w, "could not verify sign-in", 503)
		return
	}
	provider, err := s.discover(ctx)
	if err != nil {
		http.Error(w, "identity provider unavailable", 503)
		return
	}
	tokens, err := s.oauth(provider, login).Exchange(ctx, input.Code, oauth2.VerifierOption(input.Verifier))
	if err != nil {
		http.Error(w, "sign-in rejected", 401)
		return
	}
	raw, _ := tokens.Extra("id_token").(string)
	id, err := provider.Verifier(&oidc.Config{ClientID: login.ClientID}).Verify(ctx, raw)
	if err != nil || !validIDToken(id, login, nonce) {
		http.Error(w, "invalid identity token", 401)
		return
	}
	user, link, err := s.store.UserByOIDC(ctx, id.Issuer, id.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "identity not linked to a workspace user", 403)
		return
	}
	if err != nil {
		http.Error(w, "could not access user", 503)
		return
	}
	session, err := utils.OIDCSession(user, link, id.Expiry)
	if err != nil {
		http.Error(w, "could not start session", 500)
		return
	}
	audit.Login(ctx, s.store, user.ID, user.Username)
	_ = json.NewEncoder(w).Encode(session)
}

func validIDToken(id *oidc.IDToken, login models.OIDCLogin, nonce string) bool {
	if id.Issuer != login.Issuer || !models.ValidSubject(id.Subject) || nonce == "" || id.Nonce != nonce ||
		id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) || !id.Expiry.After(id.IssuedAt) {
		return false
	}
	var claims struct {
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&claims) != nil {
		return false
	}
	return claims.AuthorizedParty == login.ClientID || len(id.Audience) == 1 && claims.AuthorizedParty == ""
}
