package rest

import (
	"net/http/httptest"
	"testing"
)

func TestTrimInlineAndBlocks(t *testing.T) {
	req := httptest.NewRequest("GET", "/?text=++two++words++", nil)
	got, err := RenderMessageTemplate(`{"inline":{{trim request.query.text}},"block":{{#trim}}  {{upper (trim request.query.text)}}  {{/trim}}}`, req, nil)
	if err != nil || string(got) != `{"inline":"two  words","block":"TWO  WORDS"}` {
		t.Fatal(string(got), err)
	}
	for _, tc := range []struct{ source, want string }{
		{"{{trim '\u001f\t\r\nтекст\u0000'}}", "текст"},
		{"{{trim ' \u00a0text\u2003 '}}", "\u00a0text\u2003"},
		{`{{#trim}}   {{/trim}}`, ""},
		{"{{#trim}} \n{{#trim}}  A  B {{/trim}} \t{{/trim}}", "A  B"},
		{`{{trim (lower ' Go ')}}`, "go"},
	} {
		r := templateRenderer{}
		got, err := r.render(tc.source, len(tc.want))
		if err != nil || got != tc.want {
			t.Errorf("%q = %q, %v", tc.source, got, err)
		}
	}
}
func TestTrimValidation(t *testing.T) {
	for _, source := range []string{`{{trim}}`, `{{trim 'a' 'b'}}`, `{{trim 'a' left=true}}`, `{{#trim 'x'}}abc{{/trim}}`, `{{#trim}}x{{/upper}}`} {
		if ValidateMessageTemplate(source) == nil {
			t.Errorf("accepted %s", source)
		}
	}
	r := templateRenderer{}
	if _, err := r.render(`{{#trim}} too long {{/trim}}`, 3); err == nil {
		t.Fatal("expected output limit error")
	}
}
