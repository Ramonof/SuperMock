package rest

import (
	"net/http/httptest"
	"testing"
)

func TestArrayAddCopiesRequestArray(t *testing.T) {
	req := httptest.NewRequest("POST", "/insert?at=1", nil)
	got, err := RenderMessageTemplate(`{"after":{{arrayAdd (jsonPath request.body '$.items') (jsonPath request.body '$.new') position=request.query.at.first}},"before":{{jsonPath request.body '$.items'}}}`, req, []byte(`{"items":[false,3],"new":{"id":2}}`))
	if err != nil || string(got) != `{"after":[false,{"id":2},3],"before":[false,3]}` {
		t.Fatal(string(got), err)
	}
}

func TestArrayAddPositionsAndComposition(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		`{{arrayJoin ',' (arrayAdd (array 'a' 'b') 'c')}}`:                     "a,b,c",
		`{{arrayJoin ',' (arrayAdd (array 'a' 'b') 'c' position='END')}}`:      "a,b,c",
		`{{#each (arrayAdd (array 1 2) 0 position='Start')}}{{this}}{{/each}}`: "012",
		`{{arrayAdd (array) null position=0}}`:                                 "[null]",
		`{{arrayAdd (array 1 2) (array 3 4) position=2}}`:                      "[1,2,[3,4]]",
		`{{arrayAdd null 1}}`: "[]",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", source, got, err, want)
		}
	}
	for _, source := range []string{`{{arrayAdd (array)}}`, `{{arrayAdd (array) 1 position=-1}}`, `{{arrayAdd (array) 1 position='last'}}`, `{{arrayAdd (array) 1 position=1}}`, `{{arrayAdd 2 3}}`, `{{arrayAdd (array) 1 position=0 position=0}}`} {
		if got, err := r.render(source, 256); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
}
