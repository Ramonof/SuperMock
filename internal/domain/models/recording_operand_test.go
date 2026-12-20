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

func TestRecordingXPathOperand(t *testing.T) {
	for _, tc := range []struct {
		expr, xml, want string
		valid           bool
	}{
		{"/p:o/@id", `<o xmlns="urn:store" id="A&amp;B"/>`, "A&B", true},
		{"/p:o/p:key/text()", `<o xmlns="urn:store"><key>{{x}}</key></o>`, "{{x}}", true},
		{"/p:o/@id", `<o xmlns="urn:store" id=""/>`, "", true},
		{"/p:o/@id", `<o id="1"/>`, "", false},
		{"//id/text()", `<o><id>A</id><id>B</id></o>`, "", false},
		{"//id/text()", `<o><id>A</id>`, "", false},
		{"/o/key", `<o><key>A</key><unused>B</unused></o>`, "<key>A</key>", true},
	} {
		var m BodyMatcher
		if err := json.Unmarshal([]byte(`{"matchesXPath":{"expression":"`+tc.expr+`","equalTo":"placeholder","caseInsensitive":true},"xPathNamespaces":{"p":"urn:store"}}`), &m); err != nil {
			t.Fatal(err)
		}
		body := NewRequestBody([]byte(tc.xml), "application/xml")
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
		raw, err := json.Marshal(got)
		var restored BodyMatcher
		if value == nil || *value != tc.want || *original != "placeholder" || err != nil || json.Unmarshal(raw, &restored) != nil || !body.Matches(&RequestConditions{BodyPatterns: []BodyMatcher{restored}}) {
			t.Error(tc, string(raw), err)
		}
	}
}
