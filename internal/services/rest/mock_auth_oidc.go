package rest

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"SuperStub/internal/domain/models"
	"github.com/coreos/go-oidc/v3/oidc"
)

// Only the operator's allowlist can introduce outbound discovery targets.
// Each issuer has its own cache so an offline provider cannot block another.
type mockIssuer struct {
	issuer   string
	client   *http.Client
	keyHosts map[string]bool
	mu       sync.Mutex
	verifier *oidc.IDTokenVerifier
	refresh  time.Time
}

func loadMockIssuers() map[string]*mockIssuer {
	providers := map[string]*mockIssuer{}
	extra := map[string]bool{}
	for _, origin := range strings.Split(os.Getenv("SUPERMOCK_MOCK_OIDC_JWKS_ORIGINS"), ",") {
		origin = strings.TrimSpace(origin)
		if u, err := url.Parse(origin); err == nil && models.ValidIssuer(origin) && u.Path == "" {
			extra[u.Host] = true
		}
	}
	for _, issuer := range strings.Split(os.Getenv("SUPERMOCK_MOCK_OIDC_ISSUERS"), ",") {
		issuer = strings.TrimSpace(issuer)
		if !models.ValidIssuer(issuer) {
			continue
		}
		providers[issuer] = &mockIssuer{issuer: issuer, keyHosts: extra, client: &http.Client{
			Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}}
	}
	return providers
}

func (s *Rest) oidcSettings(in mockAuthInput) (models.MockAuth, bool) {
	if in.Header == "" {
		in.Header = "Authorization"
	}
	if s.mockIssuers[in.Issuer] == nil || !validCredentialHeader(in.Header) || in.Username != "" ||
		in.Password != "" || len(in.Matcher) != 0 || len(in.Audiences) > 32 {
		return models.MockAuth{}, false
	}
	for i, a := range in.Audiences {
		if a == "" || len(a) > 512 || a != strings.TrimSpace(a) || strings.IndexFunc(a, unicode.IsControl) >= 0 || slices.Contains(in.Audiences[:i], a) {
			return models.MockAuth{}, false
		}
	}
	return models.MockAuth{Kind: "oidc", Issuer: in.Issuer, Header: http.CanonicalHeaderKey(in.Header), Audiences: in.Audiences}, true
}

func (p *mockIssuer) discover(ctx context.Context) (*oidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Now().Before(p.refresh) {
		if p.verifier == nil {
			return nil, errors.New("mock issuer unavailable")
		}
		return p.verifier, nil
	}
	p.verifier = nil
	p.refresh = time.Now().Add(15 * time.Second)
	provider, err := oidc.NewProvider(oidc.ClientContext(ctx, p.client), p.issuer)
	if err != nil {
		if ctx.Err() != nil {
			p.refresh = time.Time{}
		}
		return nil, err
	}
	var meta struct {
		Keys string `json:"jwks_uri"`
	}
	if err = provider.Claims(&meta); err != nil {
		return nil, err
	}
	issuer, _ := url.Parse(p.issuer)
	keys, err := url.Parse(meta.Keys)
	if err != nil || keys.Scheme != "https" || keys.User != nil || keys.Fragment != "" ||
		(keys.Host != issuer.Host && !p.keyHosts[keys.Host]) {
		return nil, errors.New("untrusted mock issuer key URL")
	}
	// Caller tokens are not browser sign-in tokens. Each project specifies
	// its own set of mandatory audiences, checked after signature verification.
	p.verifier = provider.VerifierContext(oidc.ClientContext(context.Background(), p.client), &oidc.Config{SkipClientIDCheck: true})
	p.refresh = time.Now().Add(time.Hour)
	return p.verifier, nil
}

func (s *Rest) matchesOIDC(r *http.Request, auth models.MockAuth) (bool, error) {
	p := s.mockIssuers[auth.Issuer]
	if p == nil {
		return false, errors.New("mock issuer not configured")
	}
	values := r.Header.Values(auth.Header)
	if len(values) != 1 {
		return false, nil
	}
	raw := values[0]
	if scheme, token, found := strings.Cut(raw, " "); found && strings.EqualFold(scheme, "Bearer") {
		raw = token
	}
	if len(raw) > 16384 || strings.Count(raw, ".") != 2 || strings.ContainsAny(raw, " \t\r\n,") {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	verifier, err := p.discover(ctx)
	if err != nil {
		return false, err
	}
	token, err := verifier.Verify(ctx, raw)
	if err != nil || token.Issuer != auth.Issuer || token.IssuedAt.After(time.Now().Add(time.Minute)) {
		return false, nil
	}
	var claims struct {
		NotBefore int64 `json:"nbf"`
	}
	if token.Claims(&claims) != nil || claims.NotBefore > time.Now().Unix() {
		return false, nil
	}
	for _, required := range auth.Audiences {
		if !slices.Contains(token.Audience, required) {
			return false, nil
		}
	}
	return true, nil
}
