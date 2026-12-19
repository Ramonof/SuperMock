package models

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestStringJSONPathRequestFields(t *testing.T) {
	var c RequestConditions
	source := `{"headers":{"Security-Context":{"matchesJsonPath":{"expression":"$.userId","equalTo":"usr_123"}}},"cookies":{"flags":{"matchesJsonPath":"$[0]"}},"queryParameters":{"filter":{"matchesJsonPath":{"expression":"$.price","greaterThanNumber":"1.00000000000000001"}}}}`
	if err := json.Unmarshal([]byte(source), &c); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/?filter=%7B%22price%22%3A1.00000000000000002%7D", nil)
	r.Header.Set("Cookie", "flags=[1]")
	for _, tc := range []struct {
		value string
		match bool
	}{
		{`{"userId":"usr_123","other":1}`, true}, {`{"userId":"other"}`, false}, {`{}`, false}, {"bad", false}, {"", false},
	} {
		r.Header.Set("Security-Context", tc.value)
		if c.MatchesRequestFields(r) != tc.match {
			t.Fatal(tc)
		}
	}
	r.Header.Add("Security-Context", `{"userId":"usr_123"}`)
	if !c.MatchesRequestFields(r) {
		t.Fatal("second matching header")
	}
	r.URL.RawQuery = "filter=%7B%22price%22%3A1.00000000000000001%7D"
	if c.MatchesRequestFields(r) {
		t.Fatal("rounded numeric condition")
	}
	r.Header.Del("Security-Context")
	r.Header.Del("Cookie")
	if len(c.MismatchedRequestFields(r)) != 3 {
		t.Fatal(c.MismatchedRequestFields(r))
	}
}

func TestStringJSONPathRejectsInvalidAndNestedRules(t *testing.T) {
	for _, raw := range []string{
		`{"matchesJsonPath":null}`, `{"matchesJsonPath":"bad"}`,
		`{"matchesJsonPath":"$.value","equalTo":"x"}`,
		`{"matchesJsonPath":{"expression":"$.a","not":{"matchesJsonPath":"$.b"}}}`,
	} {
		var matcher StringMatcher
		if json.Unmarshal([]byte(raw), &matcher) == nil {
			t.Fatal("accepted", raw)
		}
	}
}
