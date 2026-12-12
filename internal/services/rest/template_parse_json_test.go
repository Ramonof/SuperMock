package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestParseJSONInImportedRESTResponse(t *testing.T) {
	stub := models.RestStub{Name: "labels", Type: "template", Method: "GET", Path: "/labels",
		ResponseBody: `{{parseJson request.headers.Payload 'labels'}}{{#each labels as |v k|}}{{k}}={{v}};{{/each}}{{#parseJson 'ids'}}[{{labels.z}}, 2]{{/parseJson}}{{arrayJoin ',' ids}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/projects/1/labels", nil)
	req.Header.Set("Payload", `{"z":9007199254740993,"a":"last"}`)
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "z=9007199254740993;a=last;9007199254740993,2" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestParseJSONInlineBlockAndErrors(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{"v":{{parseJson request.body}},"items":{{#parseJson}}[false,null]{{/parseJson}},"empty":{{parseJson ''}}}`, req, []byte(`{"n":[true,4]}`))
	if err != nil || string(got) != `{"v":{"n":[true,4]},"items":[false,null],"empty":{}}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for _, s := range []string{`{{parseJson}}`, `{{parseJson '[] []'}}`, `{{parseJson 'false'}}`, `{{#parseJson 'a' 'b'}}[]{{/parseJson}}`, `{{parseJson '[]' 'invalid.name'}}`} {
		if got, err := r.render(s, 128); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
}
