package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegexExtractValuesAndBindings(t *testing.T) {
	req := httptest.NewRequest("POST", "/?pattern=%5BA-Z%5D%2B", nil)
	body := []byte("abc-Z-42 def-Q-57")
	for _, tc := range []struct{ source, want string }{
		{`{"first":{{regexExtract request.body request.query.pattern}}}`, `{"first":"Z"}`},
		{`{"full":{{regexExtract request.body '([a-z]+)-([A-Z]+)'}}}`, `{"full":"abc-Z"}`},
		{`{{regexExtract request.body '([a-z]+)-([A-Z]+)-([0-9]+)' 'parts'}}[{{parts.0}},{{parts.1}},{{parts.2}},{{parts.5}}]`, `["abc","Z","42","57"]`},
		{`{{regexExtract 'aa ab' 'a(a)?(b)?' 'p'}}{{p}}`, `["a",null,null,"b"]`},
		{`[{{regexExtract 'x' '\d' default=7}},{{regexExtract 'x' '\d' 'p' default=false}},{{p.0}}]`, `[7,false,null]`},
		{`{"value":"{{regexExtract 'x' '(z)' 'p' default='a"b'}}"}`, `{"value":"a\"b"}`},
		{`[{{regexExtract 'abc' '^' default='wrong'}},{{regexExtract 'a' 'a' 'p' default='no groups'}}]`, `["","no groups"]`},
	} {
		got, err := RenderMessageTemplate(tc.source, req, body)
		if err != nil || string(got) != tc.want {
			t.Errorf("%s returned %s, %v, want %s", tc.source, got, err, tc.want)
		}
	}
}

func TestRegexExtractValidationAndLimits(t *testing.T) {
	for _, source := range []string{`{{regexExtract 'x'}}`, `{{regexExtract 'x' '('}}`, `{{regexExtract 'x' 1}}`, `{{regexExtract 'x' '.' 'invalid.name'}}`, `{{regexExtract 'x' '.' arg=true}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted %s", source)
		}
	}
	for _, source := range []string{`{{regexExtract 'abc' '\d'}}`, `{{regexExtract 'abc' 'z' default=null}}`, `{{regexExtract 'abc' '.' 'p'}}`} {
		r := templateRenderer{}
		if _, err := r.render(source, 32); err == nil {
			t.Errorf("expected error for %s", source)
		}
	}
	r := templateRenderer{body: strings.Repeat("a", 40000), bodyRead: true}
	if _, err := r.render(`{{regexExtract request.body '((a))' 'p'}}`, 1); err == nil {
		t.Fatal("capture count exceeded template work budget")
	}
}
