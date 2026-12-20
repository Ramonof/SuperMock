package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJSONPathDefaultTypes(t *testing.T) {
	req := httptest.NewRequest("POST", "/item?fallback=medium", nil)
	source := `{"value":{{jsonPath request.body '$.value' default=request.query.fallback}},"n":{{jsonPath request.body '$.unknown' default=9007199254740993}},"b":{{jsonPath request.body '$.unknown' default=false}},"nested":{{jsonPath request.body '$.unknown' default=(jsonPath request.body '$.other' default=(array 1 true))}}}`
	for value, want := range map[string]string{"null": `"medium"`, `""`: `""`, "0": "0", "false": "false", "[]": "[]", "{}": "{}", "9007199254740993": "9007199254740993"} {
		got, err := RenderMessageTemplate(source, req, []byte(`{"value":`+value+`}`))
		if err != nil || string(got) != `{"value":`+want+`,"n":9007199254740993,"b":false,"nested":[1,true]}` {
			t.Errorf("%s: %s, %v", value, got, err)
		}
	}
}

func TestJSONPathDefaultInImportedTemplate(t *testing.T) {
	var mapping wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/shirt","method":"POST"},"response":{"transformers":["response-template"],"body":"{{jsonPath request.body '$.size' default='M'}}|{{{jsonPath request.body '$.size' default=request.headers.X-Size.first}}}","headers":{"X-Size":"{{jsonPath request.body '$.size' default='M'}}"}}}`), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	service := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for input, want := range map[string]string{`{"size":"XL"}`: "XL|XL", `{"size":null}`: "M|<S>", `{}`: "M|<S>", `not json`: "M|<S>"} {
		req := httptest.NewRequest("POST", "/projects/1/shirt", strings.NewReader(input))
		req.Header.Set("X-Size", "<S>")
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != want || w.Header().Get("X-Size") != strings.Split(want, "|")[0] {
			t.Errorf("%s: %d %v %s", input, w.Code, w.Header(), w.Body)
		}
	}
}

func TestJSONPathDefaultScopeAndCollections(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: `{"rows":[{"id":"a","flag":false},{"id":"b","flag":true}],"empty":[]}`}
	for source, want := range map[string]string{
		`{{#each (jsonPath request.body '$.rows') as |row|}}{{#if (jsonPath request.body '$.flag' default=row.flag)}}Y{{else}}N{{/if}}{{#each (jsonPath request.body '$.names' default=(array row.id))}}{{this}}{{/each}}{{/each}}`: "NaYb",
		`{{jsonPath request.body '$.empty[*]' default='x'}}|{{jsonPath request.body '$.absent[*]' default='x'}}`:                                                                                                                    "[]|x",
		`{{jsonPath request.body '$.rows[?(@.id == "nobody")]' default='missing'}}`:                                                                                                                                                 "[]",
		`{{jsonPath request.body '$.rows[0].id' default=(parseDate 'bad')}}`:                                                                                                                                                        "a",
		`{{jsonPath request.body '$.x' default='<missing>'}}`:                                                                                                                                                                       "&lt;missing&gt;",
		`{{#if (eq (jsonPath request.body '$.x' default=2) 2)}}yes{{/if}}`:                                                                                                                                                          "yes",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s: %q %v", source, got, err)
		}
	}
	got, err := RenderMessageTemplate(`{"items":{{jsonPath request.body '$.missing[*]' default=(array 'x')}},"text":"{{jsonPath request.body '$.x' default='a"b'}}"}`, httptest.NewRequest("POST", "/", nil), []byte("{}"))
	if err != nil || string(got) != `{"items":["x"],"text":"a\"b"}` {
		t.Fatal(string(got), err)
	}
}

func TestJSONPathDefaultRejectsInvalidAndOversize(t *testing.T) {
	for _, s := range []string{`{{jsonPath request.body '$.id'default=1}}`, `{{jsonPath request.body '$.id' default=}}`, `{{jsonPath request.body '$.id' default=1 default=2}}`, `{{jsonPath request.body '$.id' unknown=1}}`, `{{jsonPath request.body '$[' default=2}}`, `{{xPath request.body '//id' default=1}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
	r := templateRenderer{bodyRead: true, body: "{}"}
	if _, err := r.render(`{{jsonPath request.body '$.id' default='too big'}}`, 3); err == nil {
		t.Error("ignored output limit")
	}
}

var jsonPathDefaultCases = []struct{ source, want string }{
	{`{{jsonPath '{}' '$.size' default='M'}}`, "M"},
	{`{{jsonPath '{"a":null}' '$.a' default='missing'}}`, "missing"},
	{`{{jsonPath '{"a":false}' '$.a' default='missing'}}`, "false"},
	{`{{jsonPath '{"a":0}' '$.a' default='missing'}}`, "0"},
	{`{{jsonPath '{"a":""}' '$.a' default='missing'}}`, ""},
	{`{{jsonPath '{"a":[]}' '$.a[*]' default='missing'}}`, "[]"},
	{`{{jsonPath '{}' '$.a[*]' default='missing'}}`, "missing"},
	{`{{jsonPath 'not json' '$.a' default='missing'}}`, "missing"},
	{`{{jsonPath '{}' '$.a' default=(join 'hello' 'there' ' ')}}`, "hello there"},
}

func TestJSONPathDefaultExamples(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range jsonPathDefaultCases {
		if got, err := r.render(tc.source, 256); err != nil || got != tc.want {
			t.Errorf("%s: %q %v", tc.source, got, err)
		}
	}
}

func TestWireMockJSONPathDefaultReference(t *testing.T) {
	checkWireMockReference(t, jsonPathDefaultCases)
}
