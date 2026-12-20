package models

import (
	"encoding/json"
	"testing"
)

func TestRecordingOperand(t *testing.T) {
	for _, tc := range []struct {
		source, raw, want string
		valid             bool
	}{
		{`{"equalTo":"placeholder","caseInsensitive":true}`, "A\nB", "A\nB", true},
		{`{"equalTo":"placeholder"}`, "", "", false},
		{`{"equalTo":"placeholder"}`, "\x00", "", false},
		{`{"equalTo":"placeholder"}`, "\xff", "", false},
		{`{"matchesJsonPath":{"expression":"$.a[0]","equalTo":"placeholder"}}`, `{"a":[9007199254740993]}`, "9007199254740993", true},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{"a":false}`, "false", true},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{"a":""}`, "", true},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{"a":{}}`, "", false},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{"a":[1]}`, "", false},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{"a":null}`, "", false},
		{`{"matchesJsonPath":{"expression":"$.a","equalTo":"placeholder"}}`, `{} {}`, "", false},
		{`{"matchesJsonPath":{"expression":"$.a[*]","equalTo":"placeholder"}}`, `{"a":[1]}`, "", false},
	} {
		var m BodyMatcher
		if err := json.Unmarshal([]byte(tc.source), &m); err != nil {
			t.Fatal(err)
		}
		body := NewRequestBody([]byte(tc.raw), "")
		got, ok := body.CaptureOperand(m)
		if ok != tc.valid {
			t.Error(tc, ok)
			continue
		}
		if !ok {
			continue
		}
		value, _ := got.RecordingOperand()
		original, _ := m.RecordingOperand()
		if value == nil || *value != tc.want || *original != "placeholder" || !body.Matches(&RequestConditions{BodyPatterns: []BodyMatcher{got}}) {
			t.Error(tc, value)
		}
		raw, err := json.Marshal(got)
		var restored BodyMatcher
		if err != nil || json.Unmarshal(raw, &restored) != nil || !body.Matches(&RequestConditions{BodyPatterns: []BodyMatcher{restored}}) {
			t.Fatal(string(raw), err)
		}
	}
}
