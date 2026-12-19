package utils

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

type patStore struct {
	currentUser
	digest [32]byte
}

func (s patStore) APITokenOwner(_ context.Context, digest [32]byte) (models.APITokenOwner, error) {
	if s.digest != digest {
		return models.APITokenOwner{}, errors.New("no token")
	}
	return models.APITokenOwner{User: s.user, TokenID: 11, LinkID: 12}, nil
}

func TestPersonalTokenSchemesAndIdentity(t *testing.T) {
	key, digest, err := NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	user := models.User{ID: 5, Username: "reader", Role: "user"}
	ConfigureIdentityAuth("test", patStore{currentUser{user}, digest})
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	other, _, _ := NewAPIToken()
	for _, tc := range []struct {
		header string
		ok     bool
	}{
		{"Token " + key, true}, {"Bearer " + key, true}, {"token " + key, true}, {"Token " + other, false},
		{"Token " + key + "=", false}, {"Basic " + key, false}, {"Token " + key + " other", false},
	} {
		r := httptest.NewRequest("GET", "/?apiToken="+key, nil)
		r.Header.Set("Authorization", tc.header)
		p, ok := requestPrincipal(r)
		if ok != tc.ok || ok && (p.UserID != 5 || p.APITokenID != 11 || p.OIDCLinkID != 12 || p.Role != "user") {
			t.Fatal("unexpected principal", p)
		}
		r.Header.Add("Authorization", "Token "+key)
		if _, ok := requestPrincipal(r); ok {
			t.Fatal("ambiguous authorization accepted")
		}
	}
}
