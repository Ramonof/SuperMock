package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRandomStringsAndUUIDs(t *testing.T) {
	for _, tc := range []struct{ expr, pattern string }{
		{"randomValue", "^[a-z0-9]{36}$"},
		{"randomValue type='ALPHABETIC' length=19 uppercase=true", "^[A-Z]{19}$"},
		{"randomValue type='ALPHANUMERIC' length=13 uppercase=true", "^[A-Z0-9]{13}$"},
		{"randomValue type='NUMERIC' length=16", "^[0-9]{16}$"},
		{"randomValue type='HEXADECIMAL' length=9", "^[a-f0-9]{9}$"},
		{"randomValue type='ALPHANUMERIC_AND_SYMBOLS' length=40", "^[!-}]{40}$"},
		{"randomValue type='UUID' uppercase=true length=5", "^[0-9A-F]{8}-[0-9A-F]{4}-4[0-9A-F]{3}-[89AB][0-9A-F]{3}-[0-9A-F]{12}$"},
		{"randomValue length=0", "^$"},
	} {
		r := templateRenderer{}
		got, err := r.render("{{{"+tc.expr+"}}}", 100)
		if err != nil || !regexp.MustCompile(tc.pattern).MatchString(got) {
			t.Fatalf("%s: %q, %v", tc.expr, got, err)
		}
	}
}

func TestRandomHelperValidationAndBudget(t *testing.T) {
	for _, expr := range []string{"randomValue length=-1", "randomValue length=4194305", "randomValue uppercase=1", "randomValue length=3 length=1", "randomValue length=1uppercase=true", "randomValue typo=2", "randomValue 'x'"} {
		if _, err := parseRequestTemplate("{{" + expr + "}}"); err == nil {
			t.Fatalf("accepted %s", expr)
		}
	}
	r := templateRenderer{}
	if _, err := r.render("{{randomValue length=15}}", 14); err == nil || r.randomBytes != 0 {
		t.Fatal(err, r.randomBytes)
	}
	r.randomBytes = maxTemplateOutput - 2
	if _, err := r.render("{{#if (randomValue length=3)}}ok{{/if}}", 100); err == nil {
		t.Fatal("intermediate value exceeded budget")
	}
}

func TestWireMockRandomTemplateServedPerRequest(t *testing.T) {
	var m wireMapping
	err := json.Unmarshal([]byte(`{"request":{"urlPath":"/ticket","method":"POST"},"response":{"transformers":["response-template"],"body":"{{#each (jsonPath request.body '$.sizes') as |n|}}{{randomValue length=n type='NUMERIC'}};{{/each}}{{#if (eq (randomValue length=0) '')}}ok{{/if}}","headers":{"X-Ticket":"{{randomValue type='UUID'}}"}}}`), &m)
	if err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	out, err := mappingFromStub(stub)
	if err != nil || *out.Response.Body != *m.Response.Body {
		t.Fatal(out, err)
	}
	s := newTestService(&testStore{stubs: []models.RestStub{stub}})
	var previous string
	for range 3 {
		w := httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("POST", "/projects/1/ticket", strings.NewReader(`{"sizes":[2,4]}`)))
		id := w.Header().Get("X-Ticket")
		if w.Code != 200 || !regexp.MustCompile(`^\d{2};\d{4};ok$`).MatchString(w.Body.String()) || len(id) != 36 || id == previous {
			t.Fatal(w.Code, w.Body, id)
		}
		previous = id
	}
}
