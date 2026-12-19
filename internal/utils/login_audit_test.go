package utils

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type loginAuditProvider struct {
	users []string
	fail  bool
}

func (p *loginAuditProvider) AuthenticateUser(_ context.Context, user, password string) (models.User, error) {
	if user != "alice" || password != "correct" {
		return models.User{}, errors.New("invalid")
	}
	return models.User{ID: 7, Username: "alice", Role: "user"}, nil
}

func (p *loginAuditProvider) RecordLogin(_ context.Context, id int, name string) error {
	if id != 7 {
		return errors.New("unknown account")
	}
	p.users = append(p.users, name)
	if p.fail {
		return errors.New("unavailable")
	}
	return nil
}

func TestLoginAuditOnlyForSuccessfulPasswordSignIn(t *testing.T) {
	provider := &loginAuditProvider{}
	ConfigureIdentityAuth("test-secret", provider)
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	call := func(body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		Authenticate(w, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		if w.Code != want {
			t.Fatal(w.Code)
		}
	}
	call(`{"user":"alice","pwd":"wrong"}`, 401)
	call(`{"user":"alice","pwd":"correct"}`, 200)
	if strings.Join(provider.users, ",") != "alice" {
		t.Fatal(provider.users)
	}
	provider.fail = true
	call(`{"user":"alice","pwd":"correct"}`, 200)
	if len(provider.users) != 2 {
		t.Fatal(provider.users)
	}
}
