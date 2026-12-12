package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWithImportedRESTMapping(t *testing.T) {
	stub := models.RestStub{Name: "context", Method: "POST", Type: "template", Path: "/labels", ResponseBody: `{{val (jsonPath request.body '$.order') assign='order'}}{{#with order as |o|}}{{id}}:{{#each items}}{{#with address}}{{@index}}={{city}}/{{../name}}/{{o.id}};{{else}}{{name}}?;{{/with}}{{/each}}{{/with}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/labels", strings.NewReader(`{"order":{"id":"X","items":[{"name":"A","address":{"city":"NY"}},{"name":"B"},{"name":"C","address":{"city":"LA"}}]}}`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "X:0=NY/A/X;B?;2=LA/C/X;" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestWithTypedContextAndFallback(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	got, err := RenderMessageTemplate(`{"zero":{{#with 0}}{{this}}{{else}}null{{/with}},"list":{{#with (array 1 2)}}{{.}}{{/with}},"empty":{{#with (array)}}true{{else}}false{{/with}},"root":{{#with 'inside'}}{{../request.method}}{{/with}}}`, req, nil)
	if err != nil || string(got) != `{"zero":0,"list":[1,2],"empty":false,"root":"GET"}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	s, err := r.render(`{{#each (range 7 8)}}{{#with this}}{{#if @first}}F{{/if}}{{#if (eq @index 1)}}S{{/if}}{{#if @last}}L{{/if}}{{/with}}{{/each}}`, 32)
	if s != "FSL" || err != nil {
		t.Fatal(s, err)
	}
	for _, s := range []string{`{{#with}}no{{/with}}`, `{{#with 1 extra}}x{{/with}}`, `{{#with 1 as |x y|}}x{{/with}}`, `{{#with 1}}x{{/each}}`, `{{#with 3}}{{../../missing}}{{/with}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
