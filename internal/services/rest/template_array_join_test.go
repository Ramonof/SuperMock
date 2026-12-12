package rest

import (
	"SuperStub/internal/domain/models"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArrayJoinBlockFromImportedRESTMapping(t *testing.T) {
	stub := models.RestStub{Name: "order", Method: "POST", Path: "/rows", Type: "template",
		ResponseHeaders: `{"X-Tags":"{{arrayJoin '|' (split request.query.tags.first ',')}}"}`,
		ResponseBody:    `{{#arrayJoin ',' (jsonPath request.body '$.rows') prefix='[' suffix=']' as |row|}}{"id":{{row.id}},"tags":"{{arrayJoin '/' row.tags}}"}{{/arrayJoin}}`}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/projects/1/rows?tags=one,two", strings.NewReader(`{"rows":[{"id":1,"tags":["a","b"]},{"id":2,"tags":[]}]}`))
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{stub}}).ServeStub(w, req)
	if w.Code != 200 || w.Header().Get("X-Tags") != "one|two" || w.Body.String() != `[{"id":1,"tags":"a/b"},{"id":2,"tags":""}]` {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
}

func TestArrayJoinValuesAffixesAndEmptyArray(t *testing.T) {
	r := templateRenderer{bodyRead: true, body: "[]"}
	for source, want := range map[string]string{
		`{{arrayJoin (pickRandom ':') 0 false 'z' prefix='(' suffix=')'}}`:                         "(0:false:z)",
		`{{arrayJoin ',' (jsonPath request.body '$') prefix='[' suffix=']'}}`:                      "[]",
		`{{#arrayJoin ',' (jsonPath request.body '$') prefix='[' suffix=']'}}unused{{/arrayJoin}}`: "[]",
		`{{#arrayJoin '|' 'A' 'B' as |v k|}}{{k}}={{v}}{{/arrayJoin}}`:                             "0=A|1=B",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s = %q,%v; want %q", source, got, err, want)
		}
	}
	for _, source := range []string{`{{arrayJoin ','}}`, `{{#arrayJoin ',' 'x' as |x x|}}{{x}}{{/arrayJoin}}`, `{{#arrayJoin ',' 'x'}}foo{{/each}}`} {
		if err := ValidateMessageTemplate(source); err == nil {
			t.Errorf("accepted %s", source)
		}
	}
	if _, err := r.render(`{{#arrayJoin '---' 'a' 'b'}}x{{/arrayJoin}}`, 4); err == nil {
		t.Fatal("block exceeded output limit")
	}
}
