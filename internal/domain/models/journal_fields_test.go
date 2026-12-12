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
