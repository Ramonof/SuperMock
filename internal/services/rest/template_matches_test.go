package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMatchesHelperInExpressionsAndResponses(t *testing.T) {
	r := templateRenderer{request: newRequestMetadata(httptest.NewRequest("GET", "/?pattern=%5BA-Z%5D%2B", nil), "/")}
	for _, tc := range []struct{ source, want string }{
		{`{{matches 'AB' 'A|AB'}}`, "true"}, {`{{matches 'xA' 'A'}}`, "false"},
		{`{{matches 'A1' request.query.pattern}}`, "false"},
		{`{{#matches 'XYZ' request.query.pattern}}yes{{else}}no{{/matches}}`, "yes"},
		{`{{or (matches 'abc' '[0-9]+') (matches '123' '[0-9]+')}}`, "true"},
		{`{{#if (matches 'CAP' '[a-z]+')}}yes{{else}}no{{/if}}`, "no"},
	} {
		out, err := r.render(tc.source, 16)
		if err != nil || out != tc.want {
			t.Fatalf("%s: %q, %v", tc.source, out, err)
		}
	}
	for _, source := range []string{`{{matches 'x'}}`, `{{matches 'x' '.' 'z'}}`, `{{matches 'x' '['}}`, `{{matches 'x' '.' default=true}}`, "{{matches 'x' '" + strings.Repeat("a", 16385) + "'}}"} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted invalid pattern or arguments")
		}
	}
}
