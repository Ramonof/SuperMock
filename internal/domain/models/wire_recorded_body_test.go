package models

import (
	"encoding/json"
	"testing"
)

func TestWireRecordingBodyPatterns(t *testing.T) {
	no, yes := false, true
	strict := RecordingBodyPattern{Matcher: "equalToJson", IgnoreOrder: &no, IgnoreExtra: &no}
	for _, tc := range []struct {
		spec                      RecordingBodyPattern
		mime, raw, accept, reject string
	}{
		{RecordingBodyPattern{}, "application/problem+json; charset=UTF-8", `{"n":[1,2]}`, `{"k":1,"n":[2,1]}`, `{"n":[1]}`},
		{strict, "text/plain", `{"n":[1,2]}`, `{ "n": [1,2] }`, `{"n":[2,1]}`},
		{strict, "", `{"id":5}`, `{"id":5.0}`, `{"id":5,"n":1}`},
		{RecordingBodyPattern{}, "text/plain", `{"n":1}`, `{"n":1}`, `{ "n":1}`},
		{RecordingBodyPattern{}, "application/soap+xml", "<x/>", "<x></x>", "<y/>"},
		{RecordingBodyPattern{Matcher: "equalToXml"}, "", "<x/>", "<x></x>", "<y/>"},
		{RecordingBodyPattern{Matcher: "equalTo", CaseInsensitive: &yes}, "application/json", "AbC", "aBc", "ABC!"},
		{RecordingBodyPattern{}, "application/json", "{bad", "{bad", "{BAD"},
		{RecordingBodyPattern{}, "application/json", `{"x":"\u0024{json-unit.any-string}"}`, `{"x":"\u0024{json-unit.any-string}"}`, `{"x":"secret"}`},
		{RecordingBodyPattern{}, "text/plain", "\x00A", "\x00A", "\x00a"},
	} {
		if !tc.spec.Valid() {
			t.Fatal(tc)
		}
		raw, err := json.Marshal(tc.spec.Capture([]byte(tc.raw), tc.mime))
		if err != nil {
			t.Fatal(err)
		}
		var restored BodyMatcher
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(tc, err)
		}
		req := RequestConditions{BodyPatterns: []BodyMatcher{restored}}
		if !req.MatchesBody([]byte(tc.accept)) || req.MatchesBody([]byte(tc.reject)) {
			t.Fatal(tc, string(raw))
		}
	}
	for _, spec := range []RecordingBodyPattern{{Matcher: "regex"}, {Matcher: "equalTo", IgnoreExtra: &yes}, {Matcher: "equalToXml", IgnoreOrder: &no}, {Matcher: "equalToJson", CaseInsensitive: &yes}} {
		if spec.Valid() {
			t.Fatal(spec)
		}
	}
}
