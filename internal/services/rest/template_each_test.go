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

func TestXPathEachResponse(t *testing.T) {
	const body = `<items><item id="a" class="}}">A&amp;B<i>!</i></item><item id="b">Two</item></items>`
	const start = `{{#each (xPath request.body '/items/item') as |row|}}`
	for _, tc := range []struct {
		name, template, body, want string
		status                     int
	}{
		{"node properties", start + `{{row.name}}/{{row.attributes.id}}={{row.text}};{{/each}}`, body, "item/a=A&amp;B!;item/b=Two;", 200},
		{"raw text and missing attribute", start + `{{row.attributes.none}}[{{{this.text}}}]{{/each}}`, body, "[A&B!][Two]", 200},
		{"quoted delimiter", `{{#each (xPath request.body '//item[@class="}}"]')}}{{text}}{{/each}}`, body, "A&amp;B!", 200},
		{"node and counters", `{{#each (xPath request.body '/items/item/@id')}}{{@index}}/{{@first}}/{{@last}}={{name}}:{{this}};{{/each}}`, body, "0/true/false=id:a;1/false/true=id:b;", 200},
		{"qualified subtree", `{{#each (soapXPath request.body '//id')}}{{name}}={{{this}}}{{/each}}`, soapRequest, `m:id=<m:id xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" xmlns:m="urn:orders">A&amp;B</m:id>`, 200},
		{"outer and nested scopes", start + `{{#each (xPath request.body '/items/item/@id') as |key|}}{{row.attributes.id}}{{key}};{{/each}}{{#each (xPath request.body '/absent')}}X{{else}}{{row.text}}{{/each}}{{/each}}`, body, "aa;ab;A&amp;B!ba;bb;Two", 200},
		{"empty", `before` + start + `never{{else}}empty{{/each}}after`, "<empty/>", "beforeemptyafter", 200},
		{"invalid XML", start + `never{{else}}{{request.method}}{{/each}}`, "<items>", "POST", 200},
		{"input limit", start + `{{/each}}`, strings.Repeat("a", 1<<20+1), "", 413},
		{"iteration limit", start + `{{/each}}`, "<items>" + strings.Repeat("<item/>", 4097) + "</items>", "", 500},
		{"nested iteration limit", start + start + `{{/each}}{{/each}}`, "<items>" + strings.Repeat("<item/>", 65) + "</items>", "", 500},
		{"output limit", start + strings.Repeat("x", 2049) + `{{/each}}`, "<items>" + strings.Repeat("<item/>", 2048) + "</items>", "", 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := models.RestStub{Name: "XML rows", Path: "/rows", Method: "POST", Type: "template", ResponseBody: tc.template,
				ResponseHeaders: `{"X-IDs":"{{#each (xPath request.body '//item/@id')}}{{this}}{{/each}}"}`}
			if err := validateRestStub(s); err != nil {
				t.Fatal(err)
			}
			w := httptest.NewRecorder()
			newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("POST", "/projects/7/rows", strings.NewReader(tc.body)))
			if w.Code != tc.status || (w.Code == 200 && w.Body.String() != tc.want) {
				t.Fatalf("got %d %.300q, want %d %q", w.Code, w.Body.String(), tc.status, tc.want)
			}
			if tc.body == body && w.Header().Get("X-IDs") != "ab" {
				t.Fatal(w.Header())
			}
		})
	}
	for _, invalid := range []string{start, `{{/each}}`, `{{else}}`, start + `{{else}}{{else}}{{/each}}`, start + `{{row.method}}{{/each}}`, start + `{{/each}}{{row.text}}`, `{{#each (xPath request.body '/') as row}}{{/each}}`, strings.Repeat(start+"{{else}}", 33) + strings.Repeat("{{/each}}", 33)} {
		if _, err := parseRequestTemplate(invalid); err == nil {
			t.Errorf("accepted invalid template %.80q", invalid)
		}
	}
}

func TestXPathEachContractError(t *testing.T) {
	req, err := http.NewRequest("POST", "http://localhost", strings.NewReader(soapRequest))
	if err != nil {
		t.Fatal(err)
	}
	example := `{{#each errors}}{{this}} {{#each (soapXPath request.body '//id')}}{{text}}{{/each}}{{/each}}`
	result, err := contractErrorBody(req, "text/plain", 400, errors.New("invalid order"), &openapi3.MediaType{Example: example}, false)
	if err != nil || string(result) != "invalid order A&amp;B" {
		t.Fatal(string(result), err)
	}
}
