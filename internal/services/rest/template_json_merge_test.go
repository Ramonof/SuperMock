package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJSONMergeImportedBlock(t *testing.T) {
	stub := models.RestStub{Name: "overlay", Method: "POST", Type: "template", Path: "/merge", ResponseBody: `{{#jsonMerge request.body removeNulls=true}}
	{"name":"{{request.query.q.first}}","profile":{"obsolete":null,"age":4},"items":[1],"new":{"flag":null}}
	{{/jsonMerge}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/merge?q=a%22b", strings.NewReader(`{"name":"old","profile":{"id":9007199254740993,"obsolete":1},"items":[4,5],"unchanged":null}`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	want := `{"name":"a\"b","profile":{"id":9007199254740993,"age":4},"items":[1],"unchanged":null,"new":{"flag":null}}`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestJSONMergeInlineAndSharedSource(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{parseJson request.body 'base'}}{"merged":{{jsonMerge base '{"a":{"more":3},"b":null}'}},"orig":{{base}},"text":"{{jsonMerge '{}' '{"x":1}'}}"}`, req, []byte(`{"a":{"keep":2},"b":4}`))
	want := `{"merged":{"a":{"keep":2,"more":3},"b":null},"orig":{"a":{"keep":2},"b":4},"text":"{\"x\":1}"}`
	if err != nil || string(got) != want {
		t.Fatal(string(got), err)
	}
}

func TestJSONMergeInvalidInputsAndLimits(t *testing.T) {
	r := templateRenderer{}
	for _, s := range []string{
		`{{jsonMerge '{}' 'broken'}}`, `{{jsonMerge '[]' '{}'}}`, `{{jsonMerge '{}' '[1]'}}`,
		`{{jsonMerge '{}'}}`, `{{#jsonMerge '{}'}}{{/jsonMerge}}`, `{{#jsonMerge}}{{/jsonMerge}}`,
		`{{#jsonMerge '{}' '{}'}}{}{{/jsonMerge}}`, `{{jsonMerge '{}' '{}' removeNulls='maybe'}}`,
	} {
		if got, err := r.render(s, 128); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
	if _, err := r.render(`{{jsonMerge '{"a":1}' '{"b":2}'}}`, 12); err == nil {
		t.Fatal("merged output exceeded size limit")
	}
}
