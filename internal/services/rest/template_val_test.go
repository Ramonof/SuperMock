package rest

import (
	"net/http/httptest"
	"testing"
)

func TestValNullFallbackAndTypes(t *testing.T) {
	req := httptest.NewRequest("POST", "/?q=one&tag=x&tag=y", nil)
	got, err := RenderMessageTemplate(`[{{val false or=true}},{{val 0 default=1}},{{val '' default='no'}},{{val null}},{{val request.query.missing or=request.query.q}},{{val null default='second' or='first'}},{{val (array) or=1}},{{val request.query.tag}}]`, req, nil)
	if err != nil || string(got) != `[false,0,"",null,"one","first",[],["x","y"]]` {
		t.Fatal(string(got), err)
	}
}

func TestValNestedObjectAndNumericAssignment(t *testing.T) {
	req := httptest.NewRequest("POST", "/", nil)
	got, err := RenderMessageTemplate(`{{val (jsonPath request.body '$') assign='order'}}{{val order.total assign='n'}}{"small":{{lt n 20}},"first":{{order.items.[0].id}},"ids":[{{#each order.items as |line|}}{{line.id}}{{#unless @last}},{{/unless}}{{/each}}],"all":{{order.items}}}`, req, []byte(`{"total":10,"items":[{"id":3},{"id":4}]}`))
	if err != nil || string(got) != `{"small":true,"first":3,"ids":[3,4],"all":[{"id":3},{"id":4}]}` {
		t.Fatal(string(got), err)
	}
	r := templateRenderer{}
	s, err := r.render(`{{#each (val null or=(array 'a' 'b'))}}{{this}}{{/each}}/{{val false assign='x'}}{{#if x}}bad{{else}}ok{{/if}}`, 256)
	if err != nil || s != "ab/ok" {
		t.Fatal(s, err)
	}
	for _, s := range []string{`{{val}}`, `{{val 1 2}}`, `{{val 1 assign=request.method}}`, `{{val 0 fallback=1}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestValAbsentVariableFallback(t *testing.T) {
	req := httptest.NewRequest("POST", "/?name=sam", nil)
	for source, want := range map[string]string{
		`{{#jsonArrayAdd (val existingArray or='[]')}}{"id":321,"name":"sam"}{{/jsonArrayAdd}}`: `[{"id":321,"name":"sam"}]`,
		`{{val user.name default=request.query.name.first assign='name'}}{{name}}`:              `"sam"`,
		`{{val user.[postal code] or=123}}`:                                                     `123`,
		`{{val or=(array 1 2) missing}}`:                                                        `[1,2]`,
		`{{val cart or=false assign='cart'}}{{val cart or=true}}`:                               `false`,
		`{{val 0 assign='count'}}{{val count or=5}}`:                                            `0`,
		`{{#each (array 'a') as |entry|}}{{val entry or='z'}}{{/each}}`:                         `"a"`,
	} {
		got, err := RenderMessageTemplate(source, req, nil)
		if err != nil || string(got) != want {
			t.Errorf("%s = %s, %v, want %s", source, got, err, want)
		}
	}
	for _, source := range []string{`{{missing}}`, `{{val missing}}`, `{{val request.bad or=1}}`, `{{val data.bad or=1}}`, `{{val missing..bad default=1}}`, `{{val (typo) or=1}}`, `{{val absent or=1}}{{absent}}`, `{{val absent or=typo}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted %s", source)
		}
	}
}
