package rest

import (
	"net/http/httptest"
	"testing"
)

func TestContainsHelper(t *testing.T) {
	req := httptest.NewRequest("GET", "/?tag=green&tag=blue", nil)
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	for _, tc := range []struct{ source, want string }{
		{`{{contains 'note' 'ot'}}`, "true"},
		{`{{contains 'note' 'OT'}}`, "false"},
		{`{{contains '' ''}}`, "true"},
		{`{{#contains request.query.tag 'blue'}}found{{else}}missing{{/contains}}`, "found"},
		{`{{#contains request.query.tag 'blu'}}found{{else}}missing{{/contains}}`, "missing"},
		{`{{#if (contains (array 1 2) '2')}}yes{{else}}no{{/if}}`, "no"},
		{`{{contains (array 1 2) 2}}`, "true"},
		{`{{or (contains 'abc' 'z') (contains request.query.tag 'green')}}`, "true"},
		{`{{contains request.query.unknown 'x'}}`, "false"},
	} {
		got, err := r.render(tc.source, 32)
		if err != nil || got != tc.want {
			t.Errorf("%s: %q %v", tc.source, got, err)
		}
	}
	for _, source := range []string{`{{contains 'a'}}`, `{{contains 'a' 'b' 'c'}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted %s", source)
		}
	}
}
