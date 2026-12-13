package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegexReplace(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range []struct{ source, want string }{
		{`{{regexReplace 'a1b2c3' '[0-9]' '-'}}`, "a-b-c-"},
		{`{{regexReplace 'user@host' '(\w+)@(\w+)' '$2:$1'}}`, "host:user"},
		{`{{regexReplace 'A7 A8' '(?<id>[A-Z])([0-9])' '${id}$2-$12-$0'}}`, "A7-A2-A7 A8-A2-A8"},
		{`{{regexReplace 'a b' '(a)|(b)' '$2$1'}}`, "a b"},
		{`{{regexReplace 'a' 'a' '\$1'}}`, "$1"},
		{`{{regexReplace 'a' 'z' '$7'}}`, "a"},
		{`{{regexReplace 'abc' '.*' '|'}}`, "||"},
		{`{{regexReplace 'x x' 'x|\Q.' '-'}}`, "- -"},
		{`{{regexReplace 'a b' '(a)|(\b)' '-'}}`, "-- -b-"},
		{`{{regexReplace 'а😀' '' '-'}}`, "-а-😀-"},
		{`{{regexReplace 'a' '^|a' 'X'}}`, "Xa"},
		{`{{regexReplace 'x' 'x' ''}}`, ""},
	} {
		got, err := r.render(tc.source, 512)
		if err != nil || got != tc.want {
			t.Errorf("%s = %q, %v, want %q", tc.source, got, err, tc.want)
		}
	}
}

func TestRegexReplaceJSONAndAdjacentEmptyCaptures(t *testing.T) {
	req := httptest.NewRequest("POST", "/?pattern=%28%5B0-9%5D%2B%29", nil)
	source := `{{regexExtract 'a' '(a*)' 'p'}}{"groups":{{p}},"value":{{regexReplace request.body request.query.pattern '"$1"'}}}`
	got, err := RenderMessageTemplate(source, req, []byte("sku42"))
	if err != nil || string(got) != `{"groups":["a",""],"value":"sku\"42\""}` {
		t.Fatal(string(got), err)
	}
}

func TestRegexReplaceLimitsAndErrors(t *testing.T) {
	for _, source := range []string{`{{regexReplace 'a' '.'}}`, `{{regexReplace 'a' '(' 'x'}}`, `{{regexReplace 'a' '.' 'x' default='x'}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted %s", source)
		}
	}
	for _, source := range []string{`{{regexReplace 'a' '(a)' '$2'}}`, `{{regexReplace 'a' 'a' '${unknown}'}}`, `{{regexReplace 'a' 'a' '$'}}`, `{{regexReplace 'a' 'a' 'abcdef'}}`} {
		r := templateRenderer{}
		if _, err := r.render(source, 4); err == nil {
			t.Errorf("expected error for %s", source)
		}
	}
	r := templateRenderer{body: strings.Repeat("a", 70000), bodyRead: true}
	if _, err := r.render(`{{regexReplace request.body 'a' ''}}`, 1); err == nil {
		t.Fatal("replacement count exceeded work budget")
	}
}
