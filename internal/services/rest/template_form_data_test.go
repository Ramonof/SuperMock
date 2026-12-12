package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestFormDataFromImportedRESTMapping(t *testing.T) {
	stub := models.RestStub{Name: "form", Type: "template", Method: "POST", Path: "/submit",
		ResponseBody: `{{formData request.body 'form' urlDecode=true}}{{form.title}}|{{form.tag}}|{{form.tag.first}}|{{form.tag.1}}|{{form.tag.last}}|{{#each form.tag as |v|}}{{v}}{{#unless @last}}/{{/unless}}{{/each}}|{{#if form.missing}}bad{{else}}ok{{/if}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/submit", strings.NewReader("title=caf%C3%A9+menu&tag=a&tag=b%2Bc&tag=z"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "café menu|a|a|b+c|z|a/b+c/z|ok" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestFormDataInJSONAndScopes(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{formData request.body 'f'}}{"raw":{{f}},"decoded":{{formData request.body urlDecode=true encoding='ISO-8859-1'}},"second":{{f.tag.[1]}},"single":{{f.word.first}},"absent":{{f.tag.9}}}`, req, []byte("word=caf%E9&tag=x&tag=y&flag&empty="))
	want := `{"raw":{"tag":["x","y"],"word":"caf%E9"},"decoded":{"tag":["x","y"],"word":"café"},"second":"y","single":"caf%E9","absent":null}`
	if err != nil || string(got) != want {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for _, source := range []string{`{{formData}}`, `{{formData 'x=y' 'bad.name'}}`, `{{formData 'x=%XX' urlDecode=true}}`} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	source := `{{#if (eq request.method 'POST')}}{{formData 'x=one' 'f'}}{{/if}}{{f.x}}`
	r.request = newRequestMetadata(req, "/")
	if got, err := r.render(source, 256); got != "one" || err != nil {
		t.Fatal(got, err)
	}
	r.request = newRequestMetadata(httptest.NewRequest("GET", "/", nil), "/")
	if got, err := r.render(source, 256); got != "" || err != nil {
		t.Fatal("form leaked across templates", got, err)
	}
}
