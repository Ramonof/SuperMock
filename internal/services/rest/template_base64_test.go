package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestBase64ImportedResponse(t *testing.T) {
	stub := models.RestStub{Name: "base64", Type: "template", Method: "GET", Path: "/encode", ResponseHeaders: `{"X-Encoded":"{{base64 request.headers.X-Text}}"}`, ResponseBody: `{{#base64 decode=true}}{{{request.headers.X-Encoded.first}}}{{/base64}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/encode", nil)
	req.Header.Add("X-Text", "🚲")
	req.Header.Add("X-Text", "other")
	req.Header.Set("X-Encoded", "8J+asg")
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Encoded") != "8J+asg==" || w.Body.String() != "🚲" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestBase64JSONAndValidation(t *testing.T) {
	req := httptest.NewRequest("POST", "/encoded?pad=false", nil)
	got, err := RenderMessageTemplate(`{"encoded":{{base64 request.body padding=request.query.pad.first}},"decoded":"{{base64 (base64 request.body) decode=true}}","block":{{#base64}}a"b{{/base64}}}`, req, []byte("a\"b!"))
	if err != nil || string(got) != `{"encoded":"YSJiIQ","decoded":"a\"b!","block":"YSJi"}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for _, s := range []string{`{{base64}}`, `{{#base64 'x'}}x{{/base64}}`, `{{#base64}}a{{/each}}`, `{{base64 'x' decode='no'}}`, `{{base64 'Y===' decode=true}}`} {
		if got, err := r.render(s, 32); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
	if _, err := r.render(`{{base64 'four'}}`, 7); err == nil {
		t.Fatal("exceeded encoded output limit")
	}
}
