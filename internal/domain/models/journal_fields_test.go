package models

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRecordedFieldSelection(t *testing.T) {
	u := JournalSettingsUpdate{HeaderNames: []string{"host", "x-tag", "X-TAG", "X-Missing", "X-Binary"}, QueryNames: []string{"tag", "Tag", "bad"}}
	if err := u.Validate(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "http://example.test/?tag=green&tag=blue&Tag=&bad=%00&secret=hidden", nil)
	req.Header.Add("X-Tag", "one")
	req.Header.Add("X-Tag", "two")
	req.Header.Set("X-Binary", "\xff")
	req.Header.Set("Authorization", "hidden")
	s := JournalSettings{HeaderNames: u.HeaderNames, QueryNames: u.QueryNames}
	f := s.CaptureFields(req)
	if !reflect.DeepEqual(f.Headers, map[string][]string{"Host": {"example.test"}, "X-Tag": {"one", "two"}, "X-Missing": {}}) || !reflect.DeepEqual(f.Query, map[string][]string{"tag": {"green", "blue"}, "Tag": {""}}) {
		t.Fatal(f)
	}
	for _, tc := range []struct {
		raw  string
		want bool
	}{
		{`{"headers":{"x-tag":{"equalTo":"two"}},"queryParameters":{"tag":{"matches":"bl.*"},"Tag":{"equalTo":""}}}`, true},
		{`{"headers":{"X-Missing":{"absent":true}}}`, true},
		{`{"headers":{"X-Binary":{"absent":true}}}`, false},
		{`{"queryParameters":{"never-recorded":{"absent":true}}}`, false},
		{`{"queryParameters":{"bad":{"absent":true}}}`, false},
		{`{"queryParameters":{"tag":{"absent":true}}}`, false},
	} {
		var rules RequestConditions
		if err := json.Unmarshal([]byte(tc.raw), &rules); err != nil || f.Matches(&rules) != tc.want {
			t.Fatal(tc, err)
		}
	}
	for _, u := range []JournalSettingsUpdate{{HeaderNames: []string{"X Bad"}}, {QueryNames: []string{"a\x00b"}}, {QueryNames: []string{""}}} {
		if u.Validate() == nil {
			t.Fatal(u)
		}
	}
}

func TestJournalRecordsOnlySelectedCookies(t *testing.T) {
	u := JournalSettingsUpdate{CookieNames: []string{"tier", "Tier", "missing", "tier"}}
	if err := u.Validate(); err != nil || len(u.CookieNames) != 3 {
		t.Fatal(u, err)
	}
	invalid := JournalSettingsUpdate{CookieNames: []string{"no name"}}
	if invalid.Validate() == nil {
		t.Fatal("accepted invalid cookie name")
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Add("Cookie", "tier=gold; ignored=secret; Tier=")
	r.Header.Add("Cookie", "tier=silver")
	fields := (JournalSettings{CookieNames: u.CookieNames}).CaptureFields(r)
	if !reflect.DeepEqual(fields.Cookies, map[string][]string{"Tier": {""}, "tier": {"gold", "silver"}, "missing": {}}) {
		t.Fatal(fields)
	}
	for _, tc := range []struct {
		pattern string
		want    bool
	}{
		{`{"cookies":{"tier":{"equalTo":"silver"},"missing":{"absent":true}}}`, true},
		{`{"cookies":{"ignored":{"absent":true}}}`, false},
		{`{"cookies":{"Tier":{"absent":true}}}`, false},
	} {
		var rules RequestConditions
		if err := json.Unmarshal([]byte(tc.pattern), &rules); err != nil || fields.Matches(&rules) != tc.want {
			t.Fatal(tc, err)
		}
	}
}
