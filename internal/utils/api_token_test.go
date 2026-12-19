package utils

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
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

func TestValidateTokenReturnsOnlyPublicPersonalIdentity(t *testing.T) {
	key, digest, err := NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	user := models.User{ID: 5, Username: "reader", Role: "user", PasswordHash: "must stay private"}
	ConfigureIdentityAuth("test", patStore{currentUser{user}, digest})
	t.Cleanup(func() { ConfigureAuth("", "", "") })
	check := func(headers []string, status int) {
		t.Helper()
		req := httptest.NewRequest("GET", "/validate-token", nil)
		for _, header := range headers {
			req.Header.Add("Authorization", header)
		}
		w := httptest.NewRecorder()
		ValidateToken(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), key) || strings.Contains(w.Body.String(), "private") {
			t.Fatalf("unexpected identity or leaked credential, status %d", w.Code)
		}
		if status == 200 {
			var public map[string]any
			if json.Unmarshal(w.Body.Bytes(), &public) != nil || len(public) != 3 || public["id"] != float64(5) || public["user"] != "reader" || public["role"] != "user" {
				t.Fatal("wrong public account data")
			}
		}
	}
	check([]string{"Token " + key}, 200)
	check([]string{"Bearer " + key}, 200)
	check([]string{"Bearer " + key, "Token " + key}, 401)
	ConfigureIdentityAuth("test", patStore{currentUser{user}, [32]byte{}})
	check([]string{"Bearer " + key}, 401)
}
