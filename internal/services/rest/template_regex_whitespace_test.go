package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestTemplateJavaWhitespace(t *testing.T) {
	req := httptest.NewRequest("POST", "/?pattern=%5Ch%2B", nil)
	for _, tc := range []struct {
		source string
		want   any
	}{
		{`{{regexReplace request.body '\R' '|'}}`, "a\u2009b|c"},
		{`{{regexReplace request.body request.query.pattern '-'}}`, "a-b\r\nc"},
		{`{{regexReplace request.body '(\H)\h(\H)\R(\V)' '$3$2$1'}}`, "cba"},
		{`{{regexExtract request.body '\H+\h\H' }}`, "a\u2009b"},
		{`{{matches request.body 'a\hb\Rc'}}`, true},
	} {
		got, err := RenderMessageTemplate(tc.source, req, []byte("a\u2009b\r\nc"))
		var value any
		if err != nil || json.Unmarshal(got, &value) != nil || value != tc.want {
			t.Error(tc.source, string(got), err)
		}
	}
}
