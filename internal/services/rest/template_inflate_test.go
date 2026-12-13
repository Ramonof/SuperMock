package rest

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestInflateImportedSAMLRedirect(t *testing.T) {
	stub := models.RestStub{Name: "saml", Method: "GET", Path: "/sso", Type: "template", ResponseBody: `{{{base64Inflate request.query.SAMLRequest}}}`}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"swlKLSxNLS5RyEyxVbrYdGHrxcaLTUr6dgA=", strings.TrimRight("swlKLSxNLS5RyEyxVbrYdGHrxcaLTUr6dgA=", "=")} {
		req := httptest.NewRequest("GET", "/projects/1/sso?SAMLRequest="+url.QueryEscape(input), nil)
		w := httptest.NewRecorder()
		newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != `<Request id="тест"/>` {
			t.Fatalf("got %d %q", w.Code, w.Body.String())
		}
	}
}

func TestInflateValidationAndLimits(t *testing.T) {
	for _, src := range []string{`{{base64Inflate}}`, `{{base64Inflate 'A' 'B'}}`, `{{base64Inflate 'A' padding=true}}`, `{{base64Inflate '!!'}}`, `{{base64Inflate 'AA=='}}`, `{{base64Inflate 'swlKLSxNLS5RyEyxVbrYdGHrxcaLTUr6dgB4'}}`} {
		if got, err := (&templateRenderer{}).render(src, 128); err == nil {
			t.Errorf("accepted %s as %q", src, got)
		}
	}
	tmpl := `{{{base64Inflate '7cEBDQAAAMKg2o9vDwcUAAAA8G4='}}}`
	if _, err := (&templateRenderer{}).render(tmpl, 4095); err == nil {
		t.Error("accepted oversized output")
	}
	if got, err := (&templateRenderer{}).render(tmpl, 4096); err != nil || got != strings.Repeat("x", 4096) {
		t.Fatal(len(got), err)
	}
	if _, err := (&templateRenderer{steps: 65534}).render(tmpl, 4096); err == nil {
		t.Error("ignored work budget")
	}
	if got, err := (&templateRenderer{}).render(`{{size (base64Inflate 'AwA=')}}`, 10); err != nil || got != "0" {
		t.Fatal(got, err)
	}
}
