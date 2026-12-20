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

func TestConditionalTemplateThroughStub(t *testing.T) {
	const jsonBody = `{"no":false,"yes":true,"zero":-0.0e12,"tiny":1e-999,"empty":[],"map":{},"word":"false","list":[false]}`
	for _, tc := range []struct {
		name, template, body, want string
		status                     int
	}{
		{"lazy else if", `{{#if request.query.missing}}X{{else if request.query.flag.[0]}}Y{{else if (jsonPath request.body '$.yes')}}Z{{else}}?{{/if}}`, jsonBody, "Z", 200},
		{"inverted", `a{{#unless false}}{{#if true}}T{{else}}F{{/if}}{{else}}x{{/unless}}b`, "", "aTb", 200},
		{"literal", `{{#if 'hello}}there'}}Y{{/if}}{{#if ""}}bad{{/if}}{{#if 0.00}}bad{{else if -12}}Z{{/if}}`, "", "YZ", 200},
		{"data types", `{{#if (jsonPath request.body '$.no')}}x{{/if}}{{#if (jsonPath request.body '$.zero')}}x{{/if}}{{#if (jsonPath request.body '$.tiny')}}1{{/if}}{{#if (jsonPath request.body '$.word')}}2{{/if}}{{#if (jsonPath request.body '$.empty')}}x{{/if}}{{#if (jsonPath request.body '$.map')}}3{{/if}}{{#if (jsonPath request.body '$.list[*]')}}4{{/if}}{{#unless (jsonPath request.body '$.missing')}}5{{/unless}}`, jsonBody, "12345", 200},
		{"collection vs indexed empty", `{{#if request.query.flag}}P{{/if}}{{#if request.query.flag.first}}bad{{/if}}{{#if request.query.word.first}}S{{/if}}`, "", "PS", 200},
		{"loop delimiters", `{{#each (xPath request.body '/d/i')}}{{#if @first}}[{{/if}}{{#if @index}}+{{/if}}{{text}}{{#unless @last}},{{else}}]{{/unless}}{{/each}}`, "<d><i>A</i><i>B</i></d>", "[A,+B]", 200},
		{"XPath types", `{{#if (xPath request.body '/d/empty')}}E{{/if}}{{#if (xPath request.body 'boolean(/none)')}}x{{/if}}{{#unless (xPath request.body 'count(/none)')}}0{{/unless}}`, "<d><empty/></d>", "E0", 200},
		{"SOAP scope", `{{#if (soapXPath request.body '//Header')}}bad{{else if (soapXPath request.body '//order')}}ok{{/if}}`, soapRequest, "ok", 200},
		{"nonselected body", `{{#if true}}ok{{else if (jsonPath request.body '$.yes')}}x{{else}}{{request.body}}{{/if}}`, strings.Repeat("a", 1<<20+1), "ok", 200},
		{"selected body", `{{#if (jsonPath request.body '$.yes')}}x{{/if}}`, strings.Repeat("a", 1<<20+1), "", 413},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "condition", Path: "/choose", Method: "POST", Type: "template", ResponseBody: tc.template,
				ResponseHeaders: `{"X-Choice":"{{#unless request.headers.missing}}yes{{else}}no{{/unless}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/projects/7/choose?flag=&word=false", strings.NewReader(tc.body))
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, req)
			if w.Code != tc.status || (w.Code == 200 && (w.Body.String() != tc.want || w.Header().Get("X-Choice") != "yes")) {
				t.Fatalf("got %d %q %v, want %d %q", w.Code, w.Body.String(), w.Header(), tc.status, tc.want)
			}
		})
	}
	for _, s := range []string{`{{#if true}}x`, `{{#if true}}{{/unless}}`, `{{else if true}}{{/if}}`, `{{#if true}}{{else}}{{else if false}}{{/if}}`, `{{#if (unknown)}}{{/if}}`, `{{#if true false}}{{/if}}`, `{{#unless request.unknown}}{{/unless}}`, strings.Repeat("{{#if true}}", 33) + strings.Repeat("{{/if}}", 33)} {
		if _, err := parseRequestTemplate(s); err == nil {
			t.Errorf("accepted %.80q", s)
		}
	}
}

func TestContractConditionalPreservesJSONEscaping(t *testing.T) {
	req, err := http.NewRequest("POST", "http://localhost/?q=%3Ca%3E", nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := contractErrorBody(req, "application/json", 400, errors.New("invalid"), &openapi3.MediaType{Example: map[string]any{"why": `{{#if errors}}{{request.query.q}}{{else}}OK{{/if}}`}}, false)
	if err != nil || string(result) != `{"why":"\u003ca\u003e"}` {
		t.Fatal(string(result), err)
	}
}
