package rest

import (
	"SuperStub/internal/domain/models"
	"net/http/httptest"
	"testing"
)

func TestCapitalizeAssignedRequestText(t *testing.T) {
	req := httptest.NewRequest("GET", "/?search=mock+my+API", nil)
	got, err := RenderMessageTemplate(`{{#assign 'label'}}{{capitalize request.query.search}}{{/assign}}{"label":{{label}},"folded":{{capitalize label fully=true}}}`, req, nil)
	if err != nil || string(got) != `{"label":"Mock My API","folded":"Mock My Api"}` {
		t.Fatal(string(got), err)
	}
}

func TestCapitalizeWordBoundaries(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		"{{capitalize '  école\tёжик\na-b  '}}": "  École\tЁжик\nA-b  ",
		"{{capitalize 'a\u00a0b ǳuro'}}":        "A\u00a0b ǲuro",
		"{{capitalize ''}}":                     "",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v", source, got, err)
		}
	}
	if _, err := r.render(`{{capitalize 'four'}}`, 3); err == nil {
		t.Fatal("exceeded output limit")
	}
	for _, s := range []string{`{{capitalize}}`, `{{capitalize 'a' 'b'}}`, `{{capitalize 'a' fully='invalid'}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestCaseConversionInResponseBodyAndHeaders(t *testing.T) {
	stub := models.RestStub{Name: "case", Path: "/case", Method: "GET", Type: "template",
		ResponseBody: `{{lower request.query.word}}`, ResponseHeaders: `{"X-Upper":"{{upper request.query.word}}"}`}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/case?word=Stra%C3%9Fe", nil)
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "straße" || w.Header().Get("X-Upper") != "STRASSE" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
}

func TestCaseConversionLimitsAndArguments(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{lower (upper 'ёж')}}{{upper ''}}`, 4)
	if err != nil || got != "ёж" {
		t.Fatal(got, err)
	}
	if _, err = r.render(`{{upper 'ﬃ'}}`, 2); err == nil {
		t.Fatal("uppercase result exceeded output limit")
	}
	for _, bad := range []string{`{{lower}}`, `{{upper 'a' 'b'}}`, `{{upper 'a' fully=true}}`} {
		if ValidateMessageTemplate(bad) == nil {
			t.Fatal(bad)
		}
	}
}

func TestCapitalizeFirstInMessageTemplates(t *testing.T) {
	req := httptest.NewRequest("GET", "/?city=%D1%91%D0%BB%D0%BA%D0%B0+in+MAY", nil)
	got, err := RenderMessageTemplate(`{"title":{{capitalizeFirst request.query.city}}}`, req, nil)
	if err != nil || string(got) != `{"title":"Ёлка in MAY"}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for input, want := range map[string]string{
		`{{capitalizeFirst ' padded text'}}`: " padded text",
		`{{capitalizeFirst 'ǳuro smith'}}`:   "ǲuro smith",
		`{{capitalizeFirst ''}}`:             "",
	} {
		if got, err := r.render(input, 128); err != nil || got != want {
			t.Fatal(input, got, err)
		}
	}
	for _, bad := range []string{`{{capitalizeFirst}}`, `{{capitalizeFirst 'a' fully=true}}`, `{{capitalizeFirst 'a' 'b'}}`} {
		if ValidateMessageTemplate(bad) == nil {
			t.Fatal(bad)
		}
	}
}
