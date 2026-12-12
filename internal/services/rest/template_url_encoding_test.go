package rest

import (
	"net/http/httptest"
	"testing"
)

func TestURLHelperQueryAndCharacterSets(t *testing.T) {
	req := httptest.NewRequest("GET", "/encode?msg=a+b%2Bc%2F%7E*%E7%8C%AB&charset=ISO-8859-1", nil)
	got, err := RenderMessageTemplate(`{"encoded":{{urlEncode request.query.msg}},"roundTrip":{{urlEncode (urlEncode request.query.msg) decode=true}},"latin":"{{urlEncode 'café' encoding=request.query.charset.first}}","decoded":{{#urlEncode decode=true encoding='ISO-8859-1'}}caf%E9+%2B{{/urlEncode}}}`, req, nil)
	if err != nil || string(got) != `{"encoded":"a+b%2Bc%2F%7E*%E7%8C%AB","roundTrip":"a b+c/~*猫","latin":"caf%E9","decoded":"café +"}` {
		t.Fatal(string(got), err)
	}
}

func TestURLHelperBlocksAndErrors(t *testing.T) {
	r := templateRenderer{}
	got, err := r.render(`{{#urlEncode}}say "{{#base64}}hi{{/base64}}"{{/urlEncode}}`, 128)
	if err != nil || got != "say+%22aGk%3D%22" {
		t.Fatal(got, err)
	}
	for _, source := range []string{`{{urlEncode 'a%2G' decode=true}}`, `{{urlEncode 'a%' decode=true}}`, `{{urlEncode 'x' encoding='invented-codec'}}`, `{{urlEncode 'x' padding=true}}`, `{{urlEncode}}`} {
		if got, err := r.render(source, 128); err == nil {
			t.Errorf("accepted %s as %q", source, got)
		}
	}
	if _, err := r.render(`{{urlEncode '猫'}}`, 8); err == nil {
		t.Fatal("exceeded URL output limit")
	}
}
