package models

import (
	"encoding/json"
	"testing"
	"time"
)

func TestDateAdjustmentsWithFixedClock(t *testing.T) {
	for _, tc := range []struct{ now, rule, match string }{
		{"2024-01-31T10:11:12Z", `{"equalToDateTime":"now +1 month"}`, "2024-02-29T10:11:12Z"},
		{"2024-02-29T10:11:12Z", `{"equalToDateTime":"now","expectedOffset":1,"expectedOffsetUnit":"years"}`, "2025-02-28T10:11:12Z"},
		{"2024-03-01T00:00:00Z", `{"equalToDateTime":"now -1 day"}`, "2024-02-29T00:00:00Z"},
		{"2024-09-01T12:30:00Z", `{"equalToDateTime":"now +1 months","truncateExpected":"last day of month"}`, "2024-10-30T00:00:00Z"},
		{"2024-09-01T12:30:00Z", `{"equalToDateTime":"now +1 months","truncateExpected":"last day of month","applyTruncationLast":true}`, "2024-10-31T00:00:00Z"},
		{"2024-12-31T23:59:59Z", `{"equalToDateTime":"now","truncateExpected":"first day of next year"}`, "2025-01-01T00:00:00Z"},
		{"2024-12-31T23:59:59Z", `{"equalToDateTime":"now","truncateExpected":"first day of next month"}`, "2025-01-01T00:00:00Z"},
		{"2024-12-31T23:59:59Z", `{"equalToDateTime":"now","truncateExpected":"first minute of hour"}`, "2024-12-31T23:00:00Z"},
		{"2024-12-31T23:59:59Z", `{"equalToDateTime":"now","truncateExpected":"first hour of day"}`, "2024-12-31T00:00:00Z"},
		{"2024-12-31T23:59:59Z", `{"equalToDateTime":"2024-12-01","truncateActual":"first day of month"}`, "2024-12-22T18:42:00+04:00"},
	} {
		var m StringMatcher
		if err := json.Unmarshal([]byte(tc.rule), &m); err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, tc.now)
		if err != nil || !m.date.matchesAt(tc.match, now) {
			t.Errorf("%s at %s should match %s", tc.rule, tc.now, tc.match)
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		var restored StringMatcher
		if err := json.Unmarshal(b, &restored); err != nil || !restored.date.matchesAt(tc.match, now) {
			t.Fatalf("round trip: %s %v", b, err)
		}
	}
	for _, raw := range []string{`{"before":"now","expectedOffset":3}`, `{"before":"now","expectedOffsetUnit":"days"}`, `{"before":"now +1 month","expectedOffset":3,"expectedOffsetUnit":"days"}`, `{"before":"now +3 logs"}`, `{"after":"now +1000001 hours"}`, `{"before":"now","truncateActual":"year"}`, `{"equalTo":"x","truncateExpected":"first day of month"}`} {
		var m StringMatcher
		if json.Unmarshal([]byte(raw), &m) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
