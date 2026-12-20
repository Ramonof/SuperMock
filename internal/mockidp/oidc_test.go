package mockidp

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

type sessionStore struct {
	models.DynamicState
	entry *string
}

func (s *sessionStore) Get(ctx, key string) (*string, error) { return s.entry, nil }
func (s *sessionStore) Set(ctx, key, value string) error     { s.entry = &value; return nil }
func (s *sessionStore) Delete(ctx, key string) error         { s.entry = nil; return nil }

func TestOIDCExpiredSessionCleanup(t *testing.T) {
	state := &sessionStore{}
	p := OIDC{Issuer: "http://localhost", Update: func(fn func(models.DynamicState) error) error { return fn(state) }}
	req := httptest.NewRequest("GET", authPath+"?client_id=demo&redirect_uri=http%3A%2F%2Flocalhost%2Fcb&response_type=code", nil)
	if out, err := p.Handle(req, authPath); err != nil || out.Status != 200 || state.entry == nil {
		t.Fatal(err, out.Status)
	}
	const interaction = "expired-test-session"
	raw, _ := json.Marshal(sessions{digest(interaction): {Kind: "login", Expires: time.Now().Unix() - 60, Issuer: p.Issuer, Client: "demo", Redirect: "https://example.org"}})
	value := string(raw)
	state.entry = &value
	form := url.Values{"interaction": {interaction}, "email": {"user@example.org"}}
	out, err := p.Handle(httptest.NewRequest("POST", authPath, strings.NewReader(form.Encode())), authPath)
	if err != nil || out.Status != 400 || state.entry != nil {
		t.Fatal(err, out.Status, state.entry)
	}
}
