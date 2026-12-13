package models

import (
	"encoding/json"
	"testing"
)

func TestMultiValuePatternsRespectMultiplicityAndReassignOverlaps(t *testing.T) {
	for _, tc := range []struct {
		rule   string
		values []string
		want   bool
	}{
		{`{"hasExactly":[{"equalTo":"a"},{"equalTo":"a"}]}`, []string{"a", "a"}, true},
		{`{"hasExactly":[{"equalTo":"a"},{"equalTo":"a"}]}`, []string{"a", "b"}, false},
		{`{"includes":[{"equalTo":"a"},{"equalTo":"a"}]}`, []string{"extra", "a"}, false},
		{`{"includes":[{"matches":"a.*"},{"equalTo":"a"}]}`, []string{"a", "ab", "extra"}, true},
		{`{"hasExactly":[{"matches":"a.*"},{"equalTo":"a"}]}`, []string{"a", "ab", "extra"}, false},
		{`{"hasExactly":[{"matches":"a.*"},{"equalTo":"a"}]}`, []string{"a", "ab"}, true},
		{`{"includes":[{"equalToNumber":"123.45"},{"not":{"contains":"x"}}]}`, []string{"123.450", "x"}, false},
		{`{"includes":[{"equalTo":""}]}`, []string{""}, true},
		{`{"includes":[{"equalTo":""}]}`, nil, false},
	} {
		var m StringMatcher
		if err := json.Unmarshal([]byte(tc.rule), &m); err != nil {
			t.Fatal(err)
		}
		if got := m.accepts(tc.values); got != tc.want {
			t.Fatal(tc.rule, tc.values, got)
		}
	}
	for _, bad := range []string{`{"includes":[]}`, `{"includes":null}`, `{"hasExactly":[{}]}`, `{"includes":[{"hasExactly":[{"equalTo":"a"}]}]}`, `{"hasExactly":[{"equalTo":"a"}],"includes":[{"equalTo":"b"}]}`} {
		var m StringMatcher
		if json.Unmarshal([]byte(bad), &m) == nil {
			t.Fatal(bad)
		}
	}
}
