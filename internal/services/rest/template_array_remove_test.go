package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestArrayRemoveFromImportedMapping(t *testing.T) {
	stub := models.RestStub{Name: "remove one", Type: "template", Method: "POST", Path: "/list",
		ResponseBody: `{{#each (arrayRemove (jsonPath request.body '$.items') position=request.query.at.first) as |v|}}{{v}}{{/each}}/{{arrayJoin '' (jsonPath request.body '$.items')}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/projects/1/list?at=1", strings.NewReader(`{"items":["a","b","c"]}`))
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "ac/abc" {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestArrayRemovePositionsAndTypes(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	for source, want := range map[string]string{
		`{{arrayRemove (array true null 3)}}`:                              "[true,null]",
		`{{arrayRemove (array 'one') position='END'}}`:                     "[]",
		`{{arrayRemove (array 1 (array 2)) position='start'}}`:             "[[2]]",
		`{{arrayRemove (arrayAdd (array 1 3) 2 position=1) position='1'}}`: "[1,3]",
	} {
		got, err := RenderMessageTemplate(source, req, nil)
		if err != nil || string(got) != want {
			t.Errorf("%s = %s,%v", source, got, err)
		}
	}
	for _, source := range []string{`{{arrayRemove (array)}}`, `{{arrayRemove (array 1) position=1}}`, `{{arrayRemove null}}`, `{{arrayRemove (array 1) 2}}`, `{{arrayRemove (array 1) position=0.5}}`} {
		if got, err := RenderMessageTemplate(source, req, nil); err == nil {
			t.Errorf("accepted %s as %s", source, got)
		}
	}
}
