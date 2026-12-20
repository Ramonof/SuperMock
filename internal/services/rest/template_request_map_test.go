package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequestMapsAsHelperArguments(t *testing.T) {
	req := httptest.NewRequest("GET", "/?tag=one&tag=two&name=Ada&flag=", nil)
	req.Header.Add("X-Note", "first")
	req.Header.Add("X-Note", "last")
	req.Header.Add("Cookie", "sid=1; sid=2; mode=demo")
	for src, want := range map[string]string{
		`{{size request.query}}/{{size request.headers}}/{{size originalRequest.cookies}}`: "3/2/2",
		`{{{toJson request.query}}}`: `{
  "flag" : "",
  "name" : "Ada",
  "tag" : [ "one", "two" ]
}`,
		`{{{toJson originalRequest.cookies}}}`: `{
  "mode" : "demo",
  "sid" : [ "1", "2" ]
}`,
		`{{jsonPath request.query '$.tag[1]'}}|{{jsonPath originalRequest.headers "$['x-note'][0]"}}`:         "two|first",
		`{{val request.headers assign='h'}}{{h.[x-note]}}/{{h.X-NOTE.last}}/{{h.x-note.[-2]}}`:                "first/last/first",
		`{{#with request.query}}{{name.first}}/{{tag}}/{{tag.last}}/{{tag.[0]}}{{/with}}`:                     "Ada/one/two/one",
		`{{val request.query assign='q'}}{{#each q as |v k|}}{{k}}={{v.first}},{{v.last}};{{/each}}`:          "flag=,;name=Ada,Ada;tag=one,two;",
		`{{val request.query assign='q'}}{{#each q.name}}{{this}}{{/each}}|{{#each q.tag}}{{this}};{{/each}}`: "Ada|one;two;",
	} {
		r := templateRenderer{request: newRequestMetadata(req, "/")}
		got, err := r.render(src, 2048)
		if err != nil || got != want {
			t.Errorf("%s=%q, %v, want %q", src, got, err, want)
		}
	}
	got, err := RenderMessageTemplate(`{{val request.query assign='q'}}{"params":{{q}},"sid":{{jsonPath request.cookies '$.sid'}}}`, req, nil)
	if err != nil || string(got) != `{"params":{"flag":"","name":"Ada","tag":["one","two"]},"sid":["1","2"]}` {
		t.Fatal(string(got), err)
	}
}

func TestRequestMapEmptyAndLimits(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	r := templateRenderer{request: newRequestMetadata(req, "/")}
	got, err := r.render(`{{#if request.query}}bad{{else}}{{size request.query}}/{{{toJson request.headers}}}{{/if}}`, 128)
	if err != nil || got != "0/{ }" {
		t.Fatal(got, err)
	}
	r.request = newRequestMetadata(httptest.NewRequest("GET", "/?"+strings.Repeat("x=a&", 4097), nil), "/")
	if _, err := r.render(`{{size request.query}}`, 128); err == nil {
		t.Fatal("accepted too many values")
	}
	if _, err := r.render(`{{#if request.query}}yes{{/if}}`, 128); err == nil {
		t.Fatal("accepted excessive number of conditional values")
	}
	if err := ValidateMessageTemplate(`{{request.headers}}`); err == nil {
		t.Fatal("accepted implicit dump of all headers")
	}
}
