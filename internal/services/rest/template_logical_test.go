package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestLogicalResponseHelpers(t *testing.T) {
	const data = `{"groups":[{"score":2,"active":true},{"score":9,"active":true},{"score":8,"active":false}]}`
	for _, tc := range []struct {
		name, source, body, want string
		status                   int
	}{
		{"variadic", `{{and true 1 '0'}} {{and true 1 ''}} {{or false 0 null}} {{or false 0 'false'}} {{not 0}}`, data, "true false false true true", 200},
		{"one argument", `{{and true}} {{or false}}`, data, "true false", 200},
		{"else chain", `{{#or request.query.missing false}}A{{else and (eq request.method 'POST') (not false)}}B{{else}}C{{/or}}`, data, "B", 200},
		{"nested", `{{#each (jsonPath request.body '$.groups') as |g|}}{{#and (gte g.score 5) g.active (not @first)}}Y{{else}}N{{/and}}{{/each}}`, data, "NYN", 200},
		{"empty and present", `{{#not request.query.missing}}A{{/not}}{{#if (or request.query.x (jsonPath request.body '$.empty'))}}B{{/if}}`, data, "AB", 200},
		{"short circuit", `{{and false (jsonPath request.body '$')}} {{or true (jsonPath request.body '$')}}`, strings.Repeat("x", 1<<20+1), "false true", 200},
		{"required operand", `before{{or false (jsonPath request.body '$')}}`, strings.Repeat("x", 1<<20+1), "", 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "logical", Path: "/logic", Method: "POST", Type: "template", ResponseBody: tc.source, ResponseHeaders: `{"X-Logic":"{{and request.query.x (not request.query.x.first)}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/logic?x=", strings.NewReader(tc.body)))
			if w.Code != tc.status || (tc.status == 200 && (w.Body.String() != tc.want || w.Header().Get("X-Logic") != "true")) {
				t.Fatalf("got %d %q %v", w.Code, w.Body.String(), w.Header())
			}
		})
	}
	for _, bad := range []string{`{{and}}`, `{{or }}`, `{{not true false}}`, `{{#or false}}{{/and}}`, `{{#and false (unknown true)}}{{/and}}`, "{{or " + strings.Repeat("false ", 4097) + "}}"} {
		if _, err := parseRequestTemplate(bad); err == nil {
			t.Fatalf("accepted %.100q", bad)
		}
	}
}
