package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJSONSortImportedResponse(t *testing.T) {
	stub := models.RestStub{Name: "sorted", Method: "POST", Type: "template", Path: "/sort", ResponseBody: `{{jsonSort request.body '$[0].users[*].rank' order=request.query.order.first nulls='last'}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	input := `[{"users":[{"rank":9007199254740992},{"id":"missing"},{"rank":9007199254740993},{"rank":null}]},["unchanged"]]`
	req := httptest.NewRequest("POST", "/projects/1/sort?order=desc", strings.NewReader(input))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	want := `[{"users":[{"rank":9007199254740993},{"rank":9007199254740992},{"id":"missing"},{"rank":null}]},["unchanged"]]`
	if w.Code != 200 || w.Body.String() != want {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestJSONSortKeepsSourceAndStableTies(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{parseJson request.body 'doc'}}{"sorted":{{jsonSort doc '$.a[*].v'}},"original":{{doc}}}`, req, []byte(`{"a":[{"v":true},{"id":1,"v":false},{"id":2,"v":false},{},{"v":null}]}`))
	want := `{"sorted":{"a":[{},{"v":null},{"id":1,"v":false},{"id":2,"v":false},{"v":true}]},"original":{"a":[{"v":true},{"id":1,"v":false},{"id":2,"v":false},{},{"v":null}]}}`
	if err != nil || string(got) != want {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for source, want := range map[string]string{
		`{{#each (jsonSort (array "c" "a" "b") '$[*]')}}{{this}}{{/each}}`: "abc",
		`{{jsonSort '[]' '$[*]'}}`:                      "[]",
		`{{jsonSort '[2,null,1]' '$[*]' order='desc'}}`: "[null,2,1]",
	} {
		if got, err := r.render(source, 1024); err != nil || got != want {
			t.Errorf("%s = %q, %v", source, got, err)
		}
	}
}

func TestJSONSortRejectsInvalidInputs(t *testing.T) {
	r := templateRenderer{}
	for _, source := range []string{
		`{{jsonSort 'oops' '$[*]'}}`, `{{jsonSort '[1,"2"]' '$[*]'}}`,
		`{{jsonSort '[{}]' '$[*]'}}`, `{{jsonSort '{}' '$.missing[*]'}}`,
		`{{jsonSort '{}' '$[*]'}}`, `{{jsonSort '[]' '$'}}`, `{{jsonSort '[]' '$[*][*]'}}`,
		`{{jsonSort '[]' '$[*]' order='other'}}`, `{{jsonSort '[]' '$[*]' nulls='other'}}`,
		`{{jsonSort '[]'}}`, `{{jsonSort '[]' '$[*]' extra=true}}`,
	} {
		if got, err := r.render(source, 1024); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	r.steps = 65535
	if _, err := r.render(`{{jsonSort '[3,2,1]' '$[*]'}}`, 1024); err == nil {
		t.Fatal("sort exceeded processing limit")
	}
}
