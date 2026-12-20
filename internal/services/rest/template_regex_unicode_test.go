package rest

import (
	"net/http/httptest"
	"testing"
)

func TestRegexUnicodeModeTemplates(t *testing.T) {
	req := httptest.NewRequest("POST", "/?rx=%28%3FU%29%5Cw%2B", nil)
	for _, tc := range []struct{ source, want string }{
		{`{{regexExtract request.body '(?U)\w+'}}`, `"Москва"`},
		{`{{regexExtract request.body request.query.rx}}`, `"Москва"`},
		{`{{regexReplace request.body '(?U)(\w+)\s+(\d+)' '$2:$1'}}`, `"１２:Москва"`},
		{`{{matches request.body '(?U:\w+)\s(?U:\d+)'}}`, "true"},
	} {
		got, err := RenderMessageTemplate(tc.source, req, []byte("Москва １２"))
		if err != nil || string(got) != tc.want {
			t.Error(tc.source, string(got), err)
		}
	}
}
