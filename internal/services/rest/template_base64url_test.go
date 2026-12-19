package rest

import (
	"encoding/base64"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/golang-jwt/jwt"
)

func TestTemplateURLSafeBase64(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range []struct{ expr, want string }{
		{`{{{base64 '🚲' urlSafe=true}}}`, "8J-asg=="},
		{`{{#base64 padding=false urlSafe=true}}🚲{{/base64}}`, "8J-asg"},
		{`{{base64 '8J-asg' decode=true urlSafe=true}}`, "🚲"},
		{`{{#base64 urlSafe=true decode=true}}8J-asg=={{/base64}}`, "🚲"},
		{`{{{base64 '🚲'}}}`, "8J+asg=="},
	} {
		got, err := r.render(tc.expr, 256)
		if err != nil || got != tc.want {
			t.Errorf("%s returned %q: %v", tc.expr, got, err)
		}
	}
	for _, invalid := range []string{
		`{{base64 '8J-asg' decode=true}}`,
		`{{base64 '8J+asg' decode=true urlSafe=true}}`,
		`{{base64 'abc' urlSafe='invalid'}}`,
		`{{urlEncode 'abc' urlSafe=true}}`,
	} {
		if _, err := r.render(invalid, 256); err == nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	if _, err := r.render(`{{base64 '8J-asg' urlSafe=true decode=true}}`, 3); err == nil {
		t.Fatal("ignored decoded output limit")
	}
}

func TestTemplateReadsClientProvidedJWTAsData(t *testing.T) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "alice", "team": "blue", "roles": []string{"reader"}, "icon": "🚲🚲🚲"})
	signed, err := token.SignedString([]byte("fixture-only"))
	if err != nil {
		t.Fatal(err)
	}
	payload := strings.Split(signed, ".")[1]
	if !strings.ContainsAny(payload, "-_") {
		t.Fatal("fixture needs the URL-safe alphabet")
	}
	if _, err := base64.RawURLEncoding.DecodeString(payload); err != nil {
		t.Fatal(err)
	}
	const source = `{{val (split request.headers.Authorization.first '.') assign='parts'}}{{parseJson (base64 parts.1 urlSafe=true decode=true) 'claims'}}{{claims.sub}}/{{claims.roles.0}}/{{claims.icon}}`
	stub := models.RestStub{Name: "profile", Type: "template", Method: "GET", Path: "/me", ResponseBody: source}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/me", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "alice/reader/🚲🚲🚲" {
		t.Fatalf("unexpected profile response, status %d", w.Code)
	}
}
