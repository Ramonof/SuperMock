package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestFormatJSONImportedResponse(t *testing.T) {
	stub := models.RestStub{Name: "layout", Method: "POST", Type: "template", Path: "/pretty", ResponseBody: `{{formatJson request.body format=request.query.style.first}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	for style, want := range map[string]string{
		"pretty":  "{\n  \"z\" : [ {\n    \"id\" : 9007199254740993\n  }, { } ],\n  \"a\" : [ ]\n}",
		"compact": `{"z":[{"id":9007199254740993},{}],"a":[]}`,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/projects/1/pretty?style="+style, strings.NewReader(`{ "z" : [{"id":9007199254740993}, {}], "a":[] }`))
		newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != want {
			t.Errorf("%s: %d %q; want %q", style, w.Code, w.Body.String(), want)
		}
	}
}

func TestFormatJSONBlockAndNestedSubstitutions(t *testing.T) {
	req := httptest.NewRequest("GET", "/?q=a%22b", nil)
	got, err := RenderMessageTemplate(`{"nested":{{#formatJson format='compact'}}{ "query": "{{request.query.q.first}}" }{{/formatJson}},"text":"{{formatJson '[true,null]' format='compact'}}"}`, req, nil)
	if err != nil || string(got) != `{"nested":{"query":"a\"b"},"text":"[true,null]"}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	s, err := r.render(`{{#assign 'input'}}[1,2]{{/assign}}{{formatJson input}}`, 32)
	if err != nil || s != "[ 1, 2 ]" {
		t.Fatal(s, err)
	}
	for _, s := range []string{`{{formatJson 'null trailing'}}`, `{{formatJson ''}}`, `{{formatJson '{} ' format='wide'}}`, `{{#formatJson 'input'}}[]{{/formatJson}}`} {
		if got, err := r.render(s, 128); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
	if _, err := r.render(`{{formatJson '{"x":[1,2]}'}}`, 12); err == nil {
		t.Fatal("pretty output exceeded remaining space")
	}
}
