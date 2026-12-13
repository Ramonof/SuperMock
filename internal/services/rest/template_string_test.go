package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

type stringHelperExample struct {
	expr string
	want string
}

func checkStringHelper(t *testing.T, examples []stringHelperExample, invalid ...string) {
	t.Helper()
	req := httptest.NewRequest("GET", "/example?name=%D0%BA%D0%BE%D1%82&start=1&pad=xy", nil)
	for _, tc := range examples {
		payload, err := RenderMessageTemplate("["+tc.expr+"]", req, nil)
		var values []string
		if err != nil || json.Unmarshal(payload, &values) != nil || len(values) != 1 || values[0] != tc.want {
			t.Errorf("%s: got %s, error %v, want %q", tc.expr, payload, err, tc.want)
		}
	}
	for _, expr := range invalid {
		if _, err := RenderMessageTemplate("["+expr+"]", req, nil); err == nil {
			t.Errorf("accepted %s", expr)
		}
	}
}

func TestStringSubstring(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{substring 'one two' 4}}`, "two"},
		{`{{substring 'one two' 0 3}}`, "one"},
		{`{{substring request.query.name request.query.start}}`, "от"},
		{`{{substring 'a😀b' 1 3}}`, "😀"},
		{`{{substring 'a😀b' 2 3}}`, "�"},
		{`{{substring 'abc' 3}}`, ""},
	}, `{{substring 'a' -1}}`, `{{substring 'a' 1 0}}`, `{{substring 'a' 0 2}}`, `{{substring 'a'}}`)
}

func TestStringDefaultIfEmpty(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{defaultIfEmpty '' 'anonymous'}}`, "anonymous"}, {`{{defaultIfEmpty null 'guest'}}`, "guest"},
		{`{{defaultIfEmpty request.query.missing request.query.name}}`, "кот"},
		{`{{defaultIfEmpty false 'off'}}`, "off"}, {`{{defaultIfEmpty 0 'zero'}}`, "zero"},
		{`{{defaultIfEmpty ' ' 'anonymous'}}`, " "}, {`{{defaultIfEmpty request.query.name 'none'}}`, "кот"},
		{`{{defaultIfEmpty ''}}`, ""}, {`{{substring '' 0}}`, "0"},
	}, `{{defaultIfEmpty}}`, `{{defaultIfEmpty 'a' 'b' 'c'}}`)
	payload, err := RenderMessageTemplate(`[{{defaultIfEmpty '' 7}}]`, httptest.NewRequest("GET", "/", nil), nil)
	if err != nil || string(payload) != "[7]" {
		t.Fatal(string(payload), err)
	}
}

func TestStringYesNo(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{yesno true}}`, "yes"}, {`{{yesno false}}`, "no"}, {`{{yesno null}}`, "maybe"},
		{`{{yesno (eq 'a' 'a') yes=request.query.name}}`, "кот"}, {`{{yesno false no='denied'}}`, "denied"},
		{`{{yesno null maybe='pending'}}`, "pending"},
	}, `{{yesno 'true'}}`, `{{yesno 0}}`, `{{yesno true maybee='x'}}`)
}

func TestStringLiteralReplace(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{replace 'the wrong way' 'wrong' 'right'}}`, "the right way"},
		{`{{replace '.*.*' '.*' '$1'}}`, "$1$1"},
		{`{{replace 'ааа' 'аа' 'б'}}`, "ба"},
		{`{{replace request.query.name '' '/'}}`, "/к/о/т/"},
		{`{{replace '😀' '' '/'}}`, "/�/�/"},
		{`{{replace 'a+b' '+' ''}}`, "ab"},
	}, `{{replace 'a' 'b'}}`)
	r := templateRenderer{}
	if _, err := r.render(`{{replace 'aaaa' 'a' 'xx'}}`, 7); err == nil {
		t.Fatal("exceeded output limit")
	}
}

func TestStringCut(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{cut 'red,blue,green' ','}}`, "redbluegreen"},
		{`{{cut ' a b  '}}`, "ab"},
		{`{{cut 'б.б.' '.'}}`, "бб"},
		{`{{cut request.query.name ''}}`, "кот"},
		{`{{cut null 'z'}}`, ""},
	}, `{{cut}}`, `{{cut 'a' 'a' 'z'}}`)
}

func TestStringAbbreviate(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{abbreviate 'Mocking APIs helps you develop faster' 21}}`, "Mocking APIs helps..."},
		{`{{abbreviate 'café' 4}}`, "café"},
		{`{{abbreviate '😀abcde' 5}}`, "😀..."},
		{`{{abbreviate '😀abcde' 4}}`, "�..."},
		{`{{abbreviate request.query.name 8}}`, "кот"},
	}, `{{abbreviate 'x' 3}}`, `{{abbreviate 'hello' 'NaN'}}`)
}

func TestStringCenter(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{center 'hi' size=7}}`, "  hi   "}, {`{{center 'a' size=6 pad='xy'}}`, "xyaxyx"},
		{`{{center '😀' size=4 pad='+'}}`, "+😀+"}, {`{{center 'abc' size=-1}}`, "abc"},
		{`{{center request.query.name size=5 pad=request.query.pad}}`, "xкотx"},
	}, `{{center 'a'}}`, `{{center 'a' size=2147483647}}`, `{{center 'a' size='x'}}`)
	if ValidateMessageTemplate(`{{center 'a'}}`) == nil {
		t.Fatal("accepted missing size")
	}
}

func TestStringljust(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{ljust 'x' size=6 pad='ab'}}`, "xababa"},
		{`{{ljust '😀' size=2}}`, "😀"},
		{`{{ljust 'a' size=2 pad=''}}`, "a "},
		{`{{ljust request.query.name size=request.query.start}}`, "кот"},
	}, `{{ljust 'a'}}`, `{{ljust 'a' size=2147483647}}`)
}

func TestStringrjust(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{rjust 'x' size=6 pad='ab'}}`, "ababax"},
		{`{{rjust '😀' size=2}}`, "😀"},
		{`{{rjust 'a' size=2 pad=''}}`, " a"},
		{`{{rjust request.query.name size=request.query.start}}`, "кот"},
	}, `{{rjust 'a'}}`, `{{rjust 'a' size=2147483647}}`)
}

func TestStringSlugify(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{slugify '  Mock my APIs  '}}`, "mock-my-apis"},
		{`{{slugify ' A_42: Б! '}}`, "a_42-б"},
		{`{{slugify 'a   b'}}`, "a---b"},
		{`{{slugify request.query.name}}`, "кот"},
		{`{{slugify '№🚀42'}}`, "42"},
	}, `{{slugify 'a' 'b'}}`)
}

func TestStringStripTags(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{stripTags '<greeting>hi</greeting>'}}`, "hi"},
		{`{{stripTags '<p title="x">A<br/>B</p>'}}`, "AB"},
		{`{{stripTags 'A &amp; <broken'}}`, "A &amp; <broken"},
		{`{{stripTags '<a
 class="name">кот</a>'}}`, "кот"},
		{`{{stripTags 'left <!-- note -->right'}}`, "left right"},
	}, `{{stripTags}}`, `{{stripTags 'a' 'b'}}`)
}

func TestStringWordWrap(t *testing.T) {
	checkStringHelper(t, []stringHelperExample{
		{`{{wordWrap 'one two three' 4}}`, "one\ntwo\nthree"},
		{`{{wordWrap '😀 b c' 2}}`, "😀\nb\nc"},
		{`{{wordWrap 'overlong abc' 2}}`, "overlong\nabc"},
		{`{{wordWrap '  start' 1}}`, "start"},
		{`{{wordWrap 'a    b cc' 2}}`, "a \nb\ncc"},
		{`{{wordWrap '   ' 3}}`, ""},
		{`{{wordWrap 'one two' 0}}`, "one\ntwo"},
	}, `{{wordWrap 'abc'}}`, `{{wordWrap 'abc' 'invalid'}}`)
}
