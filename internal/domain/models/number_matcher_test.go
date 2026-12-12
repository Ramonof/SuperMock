package models

import (
	"encoding/json"
	"testing"
)

func TestNumericConditions(t *testing.T) {
	for _, tc := range []struct {
		rule, actual string
		want         bool
	}{
		{`{"equalToNumber":"1.20"}`, "+0012e-1", true},
		{`{"equalToNumber":0}`, "-0e99999", true},
		{`{"lessThanNumber":"-12"}`, "-12.000000000000000001", true},
		{`{"lessThanNumber":0}`, "0", false},
		{`{"greaterThanNumber":0}`, "-.1", false},
		{`{"greaterThanNumber":"1e999999"}`, "1.1e999999", true},
		{`{"lessThanEqualNumber":1.20}`, "1.200000000000000001", false},
		{`{"greaterThanEqualNumber":"9007199254740993"}`, "9007199254740993", true},
		{`{"lessThanEqualNumber":-4}`, "-4.0", true},
		{`{"greaterThanNumber":-1}`, "-0", true},
		{`{"equalToNumber":"1"}`, "NaN", false},
		{`{"lessThanNumber":"1"}`, "abc", false},
		{`{"equalToNumber":1}`, "", false},
	} {
		var m StringMatcher
		if err := json.Unmarshal([]byte(tc.rule), &m); err != nil {
			t.Fatal(err)
		}
		if m.accepts([]string{tc.actual}) != tc.want || m.accepts(nil) {
			t.Errorf("%s vs %q", tc.rule, tc.actual)
		}
		got, err := json.Marshal(m)
		if err != nil || string(got) != tc.rule {
			t.Errorf("round trip %s -> %s (%v)", tc.rule, got, err)
		}
	}
	for _, rule := range []string{`{"equalToNumber":"NaN"}`, `{"lessThanNumber":false}`, `{"lessThanNumber":1,"greaterThanNumber":0}`, `{"greaterThanNumber":null}`, `{"equalToNumber":"+1e"}`} {
		var m StringMatcher
		if json.Unmarshal([]byte(rule), &m) == nil {
			t.Errorf("accepted %s", rule)
		}
	}
}

func TestNumericJSONPathPreservesDecimalPrecision(t *testing.T) {
	for _, expr := range []string{"$.items[0].price", "$.items[*].price", "$.items[?(@.qty > 0)].price"} {
		var c RequestConditions
		rule := `{"bodyPatterns":[{"matchesJsonPath":{"expression":"` + expr + `","and":[{"greaterThanNumber":"1.00000000000000001"},{"lessThanNumber":2}]}}]}`
		if err := json.Unmarshal([]byte(rule), &c); err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			price string
			want  bool
		}{{"1.00000000000000002", true}, {"1.00000000000000001", false}, {`"1.1"`, true}, {"null", false}} {
			body := `{"items":[{"qty":1,"price":` + tc.price + `}]}`
			if got := c.MatchesBody([]byte(body)); got != tc.want {
				t.Errorf("%s %s = %v", expr, body, got)
			}
		}
	}
}
