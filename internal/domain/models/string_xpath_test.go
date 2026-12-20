package models

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestStringXPathFields(t *testing.T) {
	const input = `{"headers":{"X-Doc":{"matchesXPath":{"expression":"/p:item/@sku","matches":"[A-Z]{2}"},"xPathNamespaces":{"p":"urn:shop"}}},"cookies":{"tag":{"matchesXPath":"//yes"}},"queryParameters":{"filter":{"includes":[{"matchesXPath":{"expression":"/q/text()","equalTo":"tea"}},{"equalTo":"other"}]}}}`
	var c RequestConditions
	if err := json.Unmarshal([]byte(input), &c); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/?filter=other&filter="+url.QueryEscape("<q>tea</q>"), nil)
	r.Header.Set("Cookie", "tag=<yes/>")
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{`<i:item xmlns:i="urn:shop" sku="AB"/>`, true},
		{`<i:item xmlns:i="urn:other" sku="AB"/>`, false},
		{`<i:item xmlns:i="urn:shop" sku="aa"/>`, false},
		{"not xml", false}, {"<q>", false},
	} {
		r.Header.Set("X-Doc", tc.value)
		if got := c.MatchesRequestFields(r); got != tc.want {
			t.Fatal(tc, c.MismatchedRequestFields(r))
		}
	}
	r.Header.Add("X-Doc", `<i:item xmlns:i="urn:shop" sku="AB"/>`)
	if !c.MatchesRequestFields(r) {
		t.Fatal("second header", c.MismatchedRequestFields(r))
	}
	r.Header.Del("Cookie")
	r.Header.Del("X-Doc")
	r.URL.RawQuery = "filter=other"
	if got := c.MismatchedRequestFields(r); len(got) != 3 {
		t.Fatal(got)
	}
}

func TestStringXPathValidation(t *testing.T) {
	for _, input := range []string{
		`{"matchesXPath":null}`, `{"matchesXPath":"//["}`,
		`{"matchesXPath":"//x","xPathNamespaces":{"p":""}}`,
		`{"equalTo":"x","xPathNamespaces":{}}`,
		`{"matchesXPath":"//x","matchesJsonPath":"$.x"}`,
		`{"matchesXPath":{"expression":"/x","not":{"matchesXPath":"/x"}}}`,
		`{"matchesJsonPath":{"expression":"$.x","not":{"matchesXPath":"/x"}}}`,
	} {
		var m StringMatcher
		if json.Unmarshal([]byte(input), &m) == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
