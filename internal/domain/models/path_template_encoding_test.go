package models

import "testing"

func TestPathTemplateKeepsEncodedDelimitersDistinct(t *testing.T) {
	const template = "/caf%C3%A9/{item};q=%2c"
	want := "a/b%2C"
	rule, err := NewPathTemplateURL(template, map[string]StringMatcher{"item": {EqualTo: &want}})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/caf%c3%a9/a%2fb%252C;q=%2C", "/café/%61%2Fb%252C;q=%2c"} {
		if !rule.Accepts(path, path) || rule.PathTemplate.Values(path)["item"] != want {
			t.Errorf("failed to match or decode %q", path)
		}
	}
	for _, path := range []string{"/café/a%2Fb%252C%3Bq=%2C", "/café/a%2Fb%252C;q=,", "/café/a/b%252C;q=%2c", "/café/bad%zz;q=%2C"} {
		if rule.Accepts(path, path) {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestPathTemplateCaptureCannotSplitEscape(t *testing.T) {
	rule, err := NewPathTemplateURL("/{a}2{b}", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rule.Accepts("/x%2Cy", "") {
		t.Fatal("treated an escape digit as a literal")
	}
	if rule.PathTemplate.Values("/x%2C2y")["a"] != "x," {
		t.Fatal("lost encoded capture")
	}
}
