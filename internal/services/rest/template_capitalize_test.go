package rest

import (
	"net/http/httptest"
	"testing"
)

func TestCapitalizeAssignedRequestText(t *testing.T) {
	req := httptest.NewRequest("GET", "/?search=mock+my+API", nil)
	got, err := RenderMessageTemplate(`{{#assign 'label'}}{{capitalize request.query.search}}{{/assign}}{"label":{{label}},"folded":{{capitalize label fully=true}}}`, req, nil)
	if err != nil || string(got) != `{"label":"Mock My API","folded":"Mock My Api"}` {
		t.Fatal(string(got), err)
	}
}

func TestCapitalizeWordBoundaries(t *testing.T) {
	r := templateRenderer{}
	for source, want := range map[string]string{
		"{{capitalize '  école\tёжик\na-b  '}}": "  École\tЁжик\nA-b  ",
		"{{capitalize 'a\u00a0b ǳuro'}}":        "A\u00a0b ǲuro",
		"{{capitalize ''}}":                     "",
	} {
		got, err := r.render(source, 256)
		if err != nil || got != want {
			t.Errorf("%q = %q, %v", source, got, err)
		}
	}
	if _, err := r.render(`{{capitalize 'four'}}`, 3); err == nil {
		t.Fatal("exceeded output limit")
	}
	for _, s := range []string{`{{capitalize}}`, `{{capitalize 'a' 'b'}}`, `{{capitalize 'a' fully='invalid'}}`} {
		if ValidateMessageTemplate(s) == nil {
			t.Errorf("accepted %s", s)
		}
	}
}
