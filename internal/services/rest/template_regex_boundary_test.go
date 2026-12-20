package rest

import (
	"net/http/httptest"
	"testing"
)

func TestRegexBoundaryTemplates(t *testing.T) {
	req := httptest.NewRequest("POST", "/?rx=%5Cb%5Cp%7BL%7D%2B%5Cb", nil)
	for _, tc := range []struct{ source, want string }{
		{`{{regexExtract request.body request.query.rx}}`, `"кофе"`},
		{`{{regexExtract request.body '\b(\p{L}+)\b' 'p'}}{{p}}`, `["кофе","茶"]`},
		{`{{regexReplace request.body '\b' '|'}}`, `"☕|кофе| |茶|!"`},
		{`{{regexReplace request.body '(?U)\b(?<word>\w+)\b' '(${word})'}}`, `"☕(кофе) (茶)!"`},
		{`{{regexReplace 'да' '(да)|(\b)' '[$1]'}}`, `"[да][]"`},
		{`{{regexReplace 'тест' '(\bт)(е)?(ст\b)' '$3$2$1'}}`, `"стет"`},
		{`{{matches 'Москва' '\bМ\Bосква\b'}}`, "true"},
		{`{{matches 'чайник' '\bчай\b.*'}}`, "false"},
	} {
		got, err := RenderMessageTemplate(tc.source, req, []byte("☕кофе 茶!"))
		if err != nil || string(got) != tc.want {
			t.Error(tc.source, string(got), err)
		}
	}
}
