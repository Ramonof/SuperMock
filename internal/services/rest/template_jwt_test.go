package rest

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/mockjwt"
	"SuperStub/internal/utils"
	"github.com/golang-jwt/jwt"
	"github.com/gorilla/mux"
)

type jwtStore struct {
	*testStore
	keys  *mockjwt.Keys
	loads int
}

func (s *jwtStore) MockJWTKeys(_ context.Context, project int) (*mockjwt.Keys, error) {
	s.loads++
	return s.keys, nil
}

func TestMockJWTTemplateAndPublicKeySet(t *testing.T) {
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{42}, 32)))
	envelope, err := mockjwt.Generate(1)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := mockjwt.Open(1, envelope)
	if err != nil {
		t.Fatal(err)
	}
	store := &jwtStore{testStore: &testStore{}, keys: keys}
	service := New(nil, store, store, store, store)
	get := func(source string) string {
		t.Helper()
		stub := models.RestStub{Name: "token", Type: "template", Method: "GET", Path: "/token", ResponseBody: source}
		m, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		stub, err = m.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		store.stubs = []models.RestStub{stub}
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/token?user=alice", nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	public := get(`{{{jwks}}}`)
	var set struct{ Keys []map[string]string }
	if json.Unmarshal([]byte(public), &set) != nil || len(set.Keys) != 1 || len(set.Keys[0]) != 6 || strings.Contains(public, "PRIVATE") || strings.Contains(public, keys.Settings(true)["hs256Secret"]) {
		t.Fatal("unexpected public key set")
	}
	jwk := set.Keys[0]
	decode := func(text string) *big.Int {
		data, err := base64.RawURLEncoding.DecodeString(text)
		if err != nil {
			t.Fatal(err)
		}
		return new(big.Int).SetBytes(data)
	}
	pub := &rsa.PublicKey{N: decode(jwk["n"]), E: int(decode(jwk["e"]).Int64())}
	token := get(`{{{jwt alg='RS256' iss='example' sub=request.query.user maxAge='12 days'
         isAdmin=true quota=23 score=0.96 roles=(array 'viewer' 'editor') signupDate=(parseDate '2017-01-02T03:04:05Z')}}}`)
	parsed, err := jwt.Parse(token, func(tk *jwt.Token) (any, error) {
		if tk.Method != jwt.SigningMethodRS256 || tk.Header["kid"] != jwk["kid"] {
			t.Fatal("wrong signing key")
		}
		return pub, nil
	})
	if err != nil || !parsed.Valid {
		t.Fatal(err)
	}
	c := parsed.Claims.(jwt.MapClaims)
	if c["iss"] != "example" || c["sub"] != "alice" || c["isAdmin"] != true || c["quota"] != float64(23) || c["score"] != 0.96 || len(c["roles"].([]any)) != 2 || c["signupDate"] != float64(1483326245) || c["exp"].(float64)-c["iat"].(float64) != 12*86400 {
		t.Fatal(c)
	}
	token = get(`{{{jwt exp=(parseDate '2099-02-23T21:22:23Z') nbf=(parseDate '2018-02-23T21:22:23Z')}}}`)
	parsed, err = jwt.Parse(token, func(tk *jwt.Token) (any, error) {
		if tk.Method != jwt.SigningMethodHS256 {
			t.Fatal("wrong default algorithm")
		}
		return []byte(keys.Settings(true)["hs256Secret"]), nil
	})
	if err != nil || !parsed.Valid || parsed.Claims.(jwt.MapClaims)["exp"] != float64(time.Date(2099, 2, 23, 21, 22, 23, 0, time.UTC).Unix()) {
		t.Fatal(err)
	}
	get(`{{jwt}} {{jwt}}`)
	if store.loads != 4 {
		t.Fatal("expected one key lookup per request", store.loads)
	}
	for _, query := range []string{"", "?includeSecret=true"} {
		req := mux.SetURLVars(httptest.NewRequest("GET", "/"+query, nil), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		service.MockJWTSettings(w, req)
		if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "PRIVATE") || strings.Contains(w.Body.String(), "hs256Secret") != (query != "") {
			t.Fatal("unexpected settings response")
		}
		w = httptest.NewRecorder()
		utils.AdminOnly(http.HandlerFunc(service.MockJWTSettings)).ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

func TestMockJWTValidationAndBudget(t *testing.T) {
	for _, source := range []string{`{{jwt alg='none'}}`, `{{jwt alg=request.query.algorithm}}`, `{{jwt exp=10 maxAge='1 day'}}`, `{{jwt maxAge='bad'}}`, `{{jwt 'positional'}}`, `{{jwks key='bad'}}`, `{{jwt sub='a' sub='b'}}`} {
		if err := ValidateMessageTemplate(source); err == nil {
			t.Error(source)
		}
	}
	r := templateRenderer{signedTokens: 16, mockKeys: func() (*mockjwt.Keys, error) { t.Fatal("budget bypassed"); return nil, nil }}
	if _, err := r.render(`{{jwt}}`, 1024); err == nil {
		t.Fatal("token limit ignored")
	}
}
