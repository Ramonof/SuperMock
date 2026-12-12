package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArrayPreservesRequestTypesAndNestedArrays(t *testing.T) {
	req := httptest.NewRequest("POST", "/array", nil)
	got, err := RenderMessageTemplate(`{"values":{{array 1 'two' true null (array 'three') (jsonPath request.body '$.item') request.method}},"empty":{{array}}}`, req, []byte(`{"item":{"id":7}}`))
	if err != nil || string(got) != `{"values":[1,"two",true,null,["three"],{"id":7},"POST"],"empty":[]}` {
		t.Fatal(string(got), err)
	}
}

func TestArrayIterationAndComposition(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		`{{arrayJoin ', ' (array 'north' 'south')}}`:                                          "north, south",
		`{{#each (array 'a' 'b') as |label|}}{{label}}{{#unless @last}}|{{/unless}}{{/each}}`: "a|b",
		`{{#each (array)}}unexpected{{else}}empty{{/each}}`:                                   "empty",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%s = %q,%v", source, got, err)
		}
	}
	if err := ValidateMessageTemplate(`{{array name=1}}`); err == nil {
		t.Fatal("accepted named array element")
	}
	r.bodyRead = true
	r.body = strings.Repeat("x", maxTemplateOutput/2)
	if _, err := r.render(`{{#if (array request.body request.body)}}yes{{/if}}`, 256); err == nil {
		t.Fatal("accepted oversized intermediate array")
	}
}
