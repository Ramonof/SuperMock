package models

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestHeaderAndCookieConditions(t *testing.T) {
	r := httptest.NewRequest("GET", "http://mock.example/test", nil)
	r.Header.Add("X-Tier", "public")
	r.Header.Add("X-Tier", "Preview")
	r.Header.Set("X-Empty", "")
	r.Header.Set("Cookie", "mode=one; mode=two; empty=")
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"headers":{"x-tier":{"equalTo":"PREVIEW","caseInsensitive":true},"Host":{"equalTo":"mock.example"}},"cookies":{"mode":{"equalTo":"two"}}}`, true},
		{`{"headers":{"x-tier":{"equalTo":"preview"}}}`, false},
		{`{"headers":{"X-Tier":{"matches":"Pre(view|set)"}}}`, true},
		{`{"headers":{"X-Tier":{"matches":"Pre|Preview"}}}`, true},
		{`{"headers":{"X-Tier":{"matches":"rev"}}}`, false},
		{`{"headers":{"X-Tier":{"doesNotMatch":"public|Preview"}}}`, false},
		{`{"headers":{"X-Tier":{"contains":"rev"}},"cookies":{"mode":{"equalTo":"missing"}}}`, false},
		{`{"cookies":{"mode":{"doesNotContain":"z"},"Mode":{"absent":true}}}`, true},
		{`{"headers":{"X-Empty":{"absent":true}}}`, false},
		{`{"cookies":{"empty":{"equalTo":""}}}`, true},
		{`{"cookies":{"missing":{"equalTo":""}}}`, false},
	} {
		var c RequestConditions
		if err := json.Unmarshal([]byte(tc.raw), &c); err != nil {
			t.Fatal(err)
		}
		if got := c.MatchesHeadersAndCookies(r); got != tc.want {
			t.Errorf("%s: matched = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestConditionsRejectInvalidConfiguration(t *testing.T) {
	for _, raw := range []string{
		`{"headers":{"X":{"matches":"("}}}`, `{"cookies":{"bad name":{"equalTo":"v"}}}`,
		`{"headers":{"X":{"absent":false}}}`, `{"headers":{"bad:field":{"contains":"v"}}}`,
		`{"headers":{"X":{"equalTo":"a","contains":"a"}}}`, `{"headers":{"x":{"absent":true},"X":{"absent":true}}}`,
		`{"cookies":{"c":{"unknown":"ignored"}}}`, `{"headers":{"X":{"contains":"a","caseInsensitive":true}}}`,
		`{"unrecognized":{}}`, `{"headers":{"X":{}}}`,
	} {
		var c RequestConditions
		if err := json.Unmarshal([]byte(raw), &c); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
