package models

import (
	"encoding/json"
	"testing"
)

func TestDateComparison(t *testing.T) {
	for _, tc := range []struct {
		rule, actual string
		want         bool
	}{
		{`{"equalToDateTime":"2024-02-29T23:30:00Z"}`, "2024-03-01T01:30:00+02:00", true},
		{`{"before":"2024-02-29T23:30:00Z"}`, "2024-03-01T01:30:00+02:00", false},
		{`{"after":"2024-02-29T23:30:00Z"}`, "2024-02-29T23:30:00.000000001Z", true},
		{`{"equalToDateTime":"2024-02-29T12:30:00"}`, "2024-02-29T12:30:00-10:00", true},
		{`{"after":"2024-02-29"}`, "2024-03-01", true},
		{`{"before":"now"}`, "1970-01-01", true},
		{`{"before":"now"}`, "2999-01-01", false},
		{`{"equalToDateTime":"2024-02-29","actualFormat":"dd/MM/yyyy"}`, "29/02/2024", true},
		{`{"equalToDateTime":"2024-02-29","actualFormat":"dd/MM/yyyy"}`, "2024-02-29", false},
		{`{"before":"2024-03-01"}`, "2024-02-30", false},
		{`{"equalToDateTime":"Sun, 06 Nov 1994 08:49:37 GMT"}`, "1994-11-06T08:49:37Z", true},
		{`{"before":"2024-03-01"}`, "", false},
	} {
		var rule StringMatcher
		if err := json.Unmarshal([]byte(tc.rule), &rule); err != nil {
			t.Fatal(err)
		}
		if got := rule.accepts([]string{tc.actual}); got != tc.want {
			t.Errorf("%s %q = %t", tc.rule, tc.actual, got)
		}
		if rule.accepts(nil) {
			t.Errorf("%s matched missing field", tc.rule)
		}
	}
	for _, raw := range []string{`{"before":"2023-02-29"}`, `{"before":"now","after":"now"}`, `{"actualFormat":"dd/MM/yyyy","contains":"1"}`, `{"before":"now","actualFormat":"typo"}`, `{"after":"now","equalTo":"now"}`} {
		var rule StringMatcher
		if json.Unmarshal([]byte(raw), &rule) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestUnixAndEpochDateConditions(t *testing.T) {
	for _, tc := range []struct {
		rule, value string
		want        bool
	}{
		{`{"equalToDateTime":"1969-12-31T23:59:59.999Z","actualFormat":"EPOCH"}`, "-1", true},
		{`{"equalToDateTime":"1969-12-31T23:59:59Z","actualFormat":"Unix"}`, "-1", true},
		{`{"after":"2020-01-01","actualFormat":"epoch"}`, "9223372036854775807", true},
		{`{"before":"2020-01-01","actualFormat":"epoch"}`, "-9223372036854775808", true},
		{`{"after":"2020-01-01","actualFormat":"unix"}`, "9223372036854775807", false},
		{`{"after":"1970-01-01","actualFormat":"epoch"}`, "1.5", false},
		{`{"equalToDateTime":"1970-01-01","actualFormat":"unix"}`, " 0", false},
	} {
		var rule StringMatcher
		if err := json.Unmarshal([]byte(tc.rule), &rule); err != nil {
			t.Fatal(err)
		}
		if got := rule.accepts([]string{tc.value}); got != tc.want {
			t.Errorf("%s on %q = %t", tc.rule, tc.value, got)
		}
	}
}
