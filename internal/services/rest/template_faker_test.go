package rest

import (
	"regexp"
	"strings"
	"testing"
)

func TestTemplateFakerNamesAndCurrencies(t *testing.T) {
	r := templateRenderer{}
	for _, tc := range []struct{ key, pattern string }{
		{"Name.name", `\S+ .+`}, {"Name.fullName", `\S+ .+`},
		{"Name.nameWithMiddle", `\S+ \S+ .+`}, {"Name.firstName", `\S`},
		{"Name.lastName", `\S`}, {"Name.prefix", `\S`}, {"Name.suffix", `\S`},
		{"Name.title", `\S`}, {"Name.username", `\S`},
		{"Currency.code", `^[A-Z]{3}$`}, {"Currency.name", `\S`},
	} {
		match := regexp.MustCompile(tc.pattern)
		got, err := r.render("{{ random '"+tc.key+"' }}", 256)
		if err != nil || !match.MatchString(got) {
			t.Errorf("%s = %q, %v", tc.key, got, err)
		}
	}
	r = templateRenderer{bodyRead: true, body: `["Currency.code","Name.firstName"]`}
	got, err := r.render("{{#each (jsonPath request.body '$') as |key|}}{{random key}};{{/each}} {{#if (random 'Name.lastName')}}ok{{/if}}", 256)
	if err != nil || !regexp.MustCompile(`^[A-Z]{3};.+; ok$`).MatchString(got) {
		t.Fatal(got, err)
	}
}

func TestTemplateFakerValidation(t *testing.T) {
	for _, src := range []string{"{{random}}", "{{random 123}}", "{{random 'unknown'}}", "{{random 'Name.name' 'Currency.name'}}", "{{random 'name.first_name'}}"} {
		if _, err := parseRequestTemplate(src); err == nil {
			t.Errorf("accepted %q", src)
		}
	}
	r := templateRenderer{bodyRead: true, body: `{"key":"unknown"}`}
	if _, err := r.render("{{random (jsonPath request.body '$.key')}}", 256); err == nil || !strings.Contains(err.Error(), "unsupported Faker key") {
		t.Fatal(err)
	}
	if _, err := r.render("{{random 'Currency.code'}}", 2); err == nil {
		t.Fatal("accepted oversized header")
	}
	r.randomBytes = maxTemplateOutput - 3
	if _, err := r.render("{{random 'Currency.code'}}", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := r.render("{{random 'Currency.code'}}", 3); err == nil {
		t.Fatal("exceeded shared generator budget")
	}
}
