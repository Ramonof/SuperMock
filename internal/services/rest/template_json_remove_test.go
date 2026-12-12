package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJSONRemoveImportedFilter(t *testing.T) {
	stub := models.RestStub{Name: "filter", Method: "POST", Type: "template", Path: "/filter", ResponseBody: `{{jsonRemove request.body '$.[?(@.id == 123)]'}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/filter", strings.NewReader(`[{"id":123},{"id":123},{"id":2,"large":9007199254740993},{"id":123}]`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != `[{"id":2,"large":9007199254740993}]` {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestJSONRemoveObjectAndSourceIsolation(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{parseJson request.body 'doc'}}{"edited":{{jsonRemove doc '$.rows[*].name'}},"original":{{doc}}}`, req, []byte(`{"rows":[{"id":1,"name":null},{"name":"b"}]}`))
	want := `{"edited":{"rows":[{"id":1},{}]},"original":{"rows":[{"id":1,"name":null},{"name":"b"}]}}`
	if err != nil || string(got) != want {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for s, want := range map[string]string{
		`{{jsonRemove '[1,2,3]' '$[-1]'}}`:                    "[1,2]",
		`{{jsonRemove '{"k":null}' '$.k'}}`:                   "{}",
		`{{jsonRemove '{ "kept": 1 }' '$.missing'}}`:          `{ "kept": 1 }`,
		`{{jsonRemove 'null' '$.missing'}}`:                   "null",
		`{{jsonRemove '[1,2]' '$[*]'}}`:                       "[]",
		`{{jsonRemove '{"a":{"a":1},"b":[{"a":2}]}' '$..a'}}`: `{"b":[{}]}`,
	} {
		if got, err := r.render(s, 512); err != nil || got != want {
			t.Errorf("%s = %q, %v", s, got, err)
		}
	}
}

func TestJSONRemoveRejectsInvalidAndExcessiveSelections(t *testing.T) {
	r := templateRenderer{}
	for _, s := range []string{`{{jsonRemove '' '$.a'}}`, `{{jsonRemove '{}' '$'}}`, `{{jsonRemove '{}' '$['}}`, `{{jsonRemove '{}'}}`, `{{jsonRemove '{}' 'a'}}`} {
		if got, err := r.render(s, 128); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
	req := httptest.NewRequest("POST", "/", nil)
	body := []byte("[" + strings.Repeat("0,", 4096) + "0]")
	if _, err := RenderMessageTemplate(`{{jsonRemove request.body '$[*]'}}`, req, body); err == nil {
		t.Fatal("accepted excessive selection")
	}
}
