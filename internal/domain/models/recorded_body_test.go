package models

import (
	"encoding/json"
	"testing"
)

func TestRecordedBodyMatcherSurvivesStorage(t *testing.T) {
	for _, tc := range []struct{ recorded, matches, misses string }{
		{`{"id":1234567890123456789,"ok":true}`, `{"ok": true,"id":1234567890123456789.0}`, `{"ok":true,"id":1234567890123456788}`},
		{`"value"`, ` "value" `, `"other"`},
		{`<n a="1" b="2"/>`, `<n b="2" a="1"></n>`, `<n a="1"/>`},
		{"<partial", "<partial", "<partial>"},
		{`{"value":"\u0024{json-unit.any-string}"}`, `{"value":"\u0024{json-unit.any-string}"}`, `{"value":"different"}`},
		{"\xff\x00A", "\xff\x00A", "\x00A"},
	} {
		original := RecordedBodyMatcher([]byte(tc.recorded))
		data, err := json.Marshal(original)
		if err != nil {
			t.Fatal(err)
		}
		var restored BodyMatcher
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		for _, m := range []BodyMatcher{original, restored} {
			c := RequestConditions{BodyPatterns: []BodyMatcher{m}}
			if !c.MatchesBody([]byte(tc.matches)) || c.MatchesBody([]byte(tc.misses)) {
				t.Fatalf("unexpected match with %s", data)
			}
		}
	}
}
