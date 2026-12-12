package models

import (
	"encoding/json"
	"testing"
)

func TestGrpcRequestMatcherRoundTrip(t *testing.T) {
	for _, tc := range []struct{ rule, match, miss string }{
		{`{"equalToJson":{"amount":9007199254740993,"flags":[2,1]},"ignoreExtraElements":true,"ignoreArrayOrder":true}`, `{"flags":[1,2],"more":true,"amount":9007199254740993}`, `{"flags":[1,2],"amount":9007199254740992}`},
		{`{"matchesJsonPath":{"expression":"$.name","contains":"desk"}}`, `{"name":"helpdesk"}`, `{"name":"billing"}`},
		{`{"equalToJson":"\"text\""}`, `"text"`, `null`},
	} {
		var m, stored GrpcRequestMatcher
		if err := json.Unmarshal([]byte(tc.rule), &m); err != nil {
			t.Fatal(err)
		}
		value, err := m.Value()
		if err != nil {
			t.Fatal(err)
		}
		if err := stored.Scan(value); err != nil {
			t.Fatal(err)
		}
		if !stored.Matches(NewRequestBody([]byte(tc.match), "application/json")) || stored.Matches(NewRequestBody([]byte(tc.miss), "application/json")) {
			t.Fatal(tc.rule, value)
		}
	}
	for _, rule := range []string{`{}`, `{"matchesXPath":"//*"}`, `{"contains":"a"}`, `{"matchesJsonPath":"$["}`, `{"equalToJson":"{"}`} {
		var m GrpcRequestMatcher
		if json.Unmarshal([]byte(rule), &m) == nil {
			t.Fatal("accepted", rule)
		}
	}
}
