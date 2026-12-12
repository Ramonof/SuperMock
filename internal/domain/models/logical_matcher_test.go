package models

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLogicalFieldMatchesSingleCandidate(t *testing.T) {
	const source = `{"queryParameters":{"tag":{"and":[{"contains":"fast"},{"or":[{"matches":"v[0-9]-.*"},{"equalTo":"local-fast"}]}]}},"cookies":{"tier":{"not":{"equalTo":"free"}}},"headers":{"x-token":{"or":[{"absent":true},{"contains":"live"}]}}}`
	var c RequestConditions
	if err := json.Unmarshal([]byte(source), &c); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query, cookie, header string
		want                  bool
	}{
		{"tag=v1-fast", "tier=paid", "", true}, {"tag=no&tag=local-fast", "tier=paid", "live", true},
		{"tag=fast&tag=v1-slow", "tier=paid", "", false}, {"tag=local-fast", "tier=free", "live", false},
		{"tag=local-fast", "", "preview", false}, {"", "", "", false},
	} {
		r := httptest.NewRequest("GET", "/items?"+tc.query, nil)
		r.Header.Set("Cookie", tc.cookie)
		if tc.header != "" {
			r.Header.Set("X-Token", tc.header)
		}
		if c.MatchesRequestFields(r) != tc.want {
			t.Error(tc)
		}
		if got := c.MismatchedRequestFields(r); (len(got) == 0) != tc.want {
			t.Error(tc, got)
		}
	}
}

func TestLogicalBodyAlternativesAndSubSelections(t *testing.T) {
	for _, tc := range []struct {
		rule, body string
		want       bool
	}{
		{`{"or":[{"equalToJson":{"a":1}},{"equalToXml":"<a/>"}]}`, "<a/>", true},
		{`{"or":[{"equalToXml":"<a/>"},{"binaryEqualTo":"Yg=="}]}`, "b", true},
		{`{"and":[{"matchesXPath":"//a"},{"not":{"contains":"skip"}}]}`, "<a>skip</a>", false},
		{`{"or":[{"absent":true},{"contains":"id"}]}`, "", true},
		{`{"matchesJsonPath":{"expression":"$.tag","or":[{"absent":true},{"equalTo":"x"}]}}`, "{}", true},
		{`{"matchesJsonPath":{"expression":"$.tag","or":[{"absent":true},{"equalTo":"x"}]}}`, `{"tag":"no"}`, false},
		{`{"matchesXPath":{"expression":"//a/text()","and":[{"contains":"ok"},{"not":{"equalTo":"ok"}}]}}`, "<a>okay</a>", true},
	} {
		var c RequestConditions
		if err := json.Unmarshal([]byte(`{"bodyPatterns":[`+tc.rule+`]}`), &c); err != nil {
			t.Fatal(err)
		}
		data, err := c.Value()
		var reloaded RequestConditions
		if err != nil || reloaded.Scan(data) != nil || reloaded.MatchesBody([]byte(tc.body)) != tc.want {
			t.Fatalf("%s %s: %v", tc.rule, data, err)
		}
	}
}

func TestInvalidLogicalMatcher(t *testing.T) {
	deep := strings.Repeat(`{"not":`, 18) + `{"absent":true}` + strings.Repeat("}", 18)
	wide := `{"and":[` + strings.Repeat(`{"equalTo":"x"},`, 255) + `{"equalTo":"x"}]}`
	for _, bad := range []string{deep, wide, `{"and":[]}`, `{"or":[{"equalTo":"x"}]}`, `{"not":null}`, `{"not":[{"equalTo":"x"}]}`, `{"and":[{"equalTo":"x"},{"invalid":true}]}`, `{"or":null,"contains":"x"}`} {
		var field StringMatcher
		var body BodyMatcher
		if json.Unmarshal([]byte(bad), &field) == nil || json.Unmarshal([]byte(bad), &body) == nil {
			t.Errorf("accepted %.120s", bad)
		}
	}
}
