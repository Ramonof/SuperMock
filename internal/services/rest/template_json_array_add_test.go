package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJSONArrayAddImportedNestedResponse(t *testing.T) {
	stub := models.RestStub{Name: "recent", Method: "POST", Type: "template", Path: "/recent", ResponseBody: `{{#jsonArrayAdd request.body jsonPath='$[0].names' maxItems=2 flatten=true}}["{{request.query.q.first}}",9007199254740993]{{/jsonArrayAdd}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/recent?q=a%22b", strings.NewReader(`[{"names":["old"]},{"names":["preserved"]}]`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != `[{"names":["a\"b",9007199254740993]},{"names":["preserved"]}]` {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestJSONArrayAddInlineKeepsLastItemsAndSource(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{parseJson request.body 'a'}}{"nested":{{jsonArrayAdd a '[3,4]'}},"recent":{{jsonArrayAdd a 'null' maxItems=2}},"original":{{a}}}`, req, []byte("[1,2]"))
	if err != nil || string(got) != `{"nested":[1,2,[3,4]],"recent":[2,null],"original":[1,2]}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	for s, want := range map[string]string{
		`{{jsonArrayAdd '[]' '"text"' jsonPath='$'}}`:              `["text"]`,
		`{{jsonArrayAdd '[1]' '[2,3,4]' flatten=true maxItems=1}}`: "[4]",
		`{{jsonArrayAdd '[1]' '2' maxItems=0}}`:                    "[]",
		`{{jsonArrayAdd '[1]' '[]' flatten=true}}`:                 "[1]",
	} {
		if got, err := r.render(s, 128); err != nil || got != want {
			t.Errorf("%s = %q, %v", s, got, err)
		}
	}
}

func TestJSONArrayAddInvalidInput(t *testing.T) {
	r := templateRenderer{}
	for _, s := range []string{
		`{{jsonArrayAdd '[]' 'broken'}}`, `{{jsonArrayAdd '{}' '1'}}`, `{{jsonArrayAdd '[]' '1' jsonPath='$.absent'}}`,
		`{{jsonArrayAdd '[]' '1' jsonPath='$['}}`, `{{jsonArrayAdd '[]' '1' maxItems=-1}}`,
		`{{jsonArrayAdd '[]' '1' maxItems=1.2}}`, `{{jsonArrayAdd '[]' '1' flatten='wrong'}}`,
		`{{jsonArrayAdd '[]'}}`, `{{#jsonArrayAdd}}1{{/jsonArrayAdd}}`,
	} {
		if got, err := r.render(s, 256); err == nil {
			t.Errorf("accepted %s as %q", s, got)
		}
	}
}
