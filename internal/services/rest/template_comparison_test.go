package rest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/getkin/kin-openapi/openapi3"
)

func TestTemplateComparisons(t *testing.T) {
	const payload = `{"a":9007199254740993,"b":9007199254740992,"goods":[{"qty":2},{"qty":12}],"left":{"z":3.0,"a":[true,null]},"right":{"a":[true,null],"z":3}}`
	for _, tc := range []struct {
		name, source, want string
		status             int
	}{
		{"else chain", `{{#eq request.query.mode.first 'test'}}T{{else eq request.query.mode.first 'real'}}R{{else}}X{{/eq}}`, "R", 200},
		{"typed equality", `{{eq 2 2.00}} {{neq '2' 2}} {{eq false 'false'}} {{eq null request.query.missing.first}}`, "true true false true", 200},
		{"nested if and inline", `{{#if (eq (gte (jsonPath request.body '$.a') 9007199254740993) true)}}{{gt (jsonPath request.body '$.a') (jsonPath request.body '$.b')}}{{/if}}`, "true", 200},
		{"collection equality", `{{eq request.query.mode 'real'}} {{eq request.query.mode.first 'real'}} {{eq (jsonPath request.body '$.left') (jsonPath request.body '$.right')}}`, "false true true", 200},
		{"list order", `{{eq (jsonPath request.body '$.goods[*].qty') (jsonPath request.body '$.goods[::-1].qty')}}`, "false", 200},
		{"per-row", `{{#each (jsonPath request.body '$.goods') as |row|}}{{#lt row.qty 5}}low{{else gte row.qty 10}}high{{else}}normal{{/lt}}/{{eq @index 0}};{{/each}}`, "low/true;high/false;", 200},
		{"zero and exponent", `{{lte -0 0.0}} {{gt 1e400 9e399}} {{lt -12 -11}} {{gt 2 2}}`, "true true true false", 200},
		{"UTF-16 ordering", `{{lt '😀' ''}} {{gte 'Adam' 'Dan'}} {{gte true false}}`, "true false true", 200},
		{"escaped quote and delimiters", `{{#unless (neq 'a\'b}}' "a'b}}")}}ok{{/unless}}`, "ok", 200},
		{"mixed order", `before{{#gt request.query.mode.first 5}}after{{/gt}}`, "", 500},
		{"absent order", `{{lte null 5}}`, "", 500},
		{"skipped branch", `{{#if true}}ok{{else gt true 2}}never{{/if}}`, "ok", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "compare", Path: "/choose", Method: "POST", Type: "template", ResponseBody: tc.source,
				ResponseHeaders: `{"X-Mode":"{{eq request.query.mode.first 'real'}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/choose?mode=real", strings.NewReader(payload)))
			if w.Code != tc.status || (tc.status == 200 && (w.Body.String() != tc.want || w.Header().Get("X-Mode") != "true")) {
				t.Fatalf("got %d %q %v", w.Code, w.Body.String(), w.Header())
			}
			if tc.status == 500 && w.Header().Get("X-Mode") != "" {
				t.Fatal("partial response", w.Header())
			}
		})
	}
	for _, bad := range []string{`{{eq 1}}`, `{{eq 1 2 3}}`, `{{eq 'a''b'}}`, `{{#gt 2 1}}{{/lt}}`, `{{#if (eq true)}}bad{{/if}}`, `{{#eq 1 2}}{{else nope 3}}x{{/eq}}`, `{{eq (unknown request.method) 'GET'}}`, "{{#if " + strings.Repeat("(eq true ", 34) + "true" + strings.Repeat(")", 34) + "}}{{/if}}"} {
		if _, err := parseRequestTemplate(bad); err == nil {
			t.Errorf("accepted %.100q", bad)
		}
	}
}

func TestComparisonInContractErrors(t *testing.T) {
	req, err := http.NewRequest("POST", "http://localhost", nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := contractErrorBody(req, "text/plain", 422, errors.New("bad order"), &openapi3.MediaType{Example: `{{#eq response.status 422}}{{#each errors}}{{eq this 'bad order'}}{{/each}}{{/eq}}`}, false)
	if err != nil || string(r) != "true" {
		t.Fatal(string(r), err)
	}
}
