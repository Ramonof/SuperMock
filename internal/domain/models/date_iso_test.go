package models

import (
	"testing"
	"time"
)

func TestISODateDefaultMatching(t *testing.T) {
	for _, tc := range []struct{ value, stamp, wall string }{
		{"2024-03-01T12:30Z", "2024-03-01T12:30:00Z", "12:30"},
		{"2024-03-01t12:30:00z", "2024-03-01T12:30:00Z", "12:30"},
		{"2024-03-01T12:30+03", "2024-03-01T09:30:00Z", "12:30"},
		{"2024-03-01T12:30-03:30", "2024-03-01T16:00:00Z", "12:30"},
		{"2024-03-01T12:30:00-03:30:01", "2024-03-01T16:00:01Z", "12:30"},
		{"2024-03-01T12:30:00.123456789+01:00:30", "2024-03-01T11:29:30.123456789Z", "12:30"},
		{"2024-03-01T12:30Z[Europe/Paris]", "2024-03-01T12:30:00Z", "13:30"},
		{"2024-03-01T12:30+03:00[+01:00]", "2024-03-01T09:30:00Z", "10:30"},
		{"2024-03-01T12:30:00+08:00[America/New_York]", "2024-03-01T04:30:00Z", "23:30"},
		{"2024-10-27T02:30+02:00[Europe/Paris]", "2024-10-27T00:30:00Z", "02:30"},
		{"2024-10-27T02:30+01:00[Europe/Paris]", "2024-10-27T01:30:00Z", "02:30"},
		{"2024-03-31T02:30+01:00[Europe/Paris]", "2024-03-31T01:30:00Z", "03:30"},
	} {
		got, zoned, err := parseDate(tc.value)
		if err != nil || !zoned || got.UTC().Format(time.RFC3339Nano) != tc.stamp || got.Format("15:04") != tc.wall {
			t.Errorf("%s: %v zoned=%v err=%v", tc.value, got, zoned, err)
		}
	}
	for _, local := range []string{"2024-03-01", "2024-03-01t12:30", "2024-03-01T12:30:00.1"} {
		if _, zoned, err := parseDate(local); err != nil || zoned {
			t.Errorf("%s: %v %v", local, zoned, err)
		}
	}
}

func TestISODateRejectsInvalidOffsetsAndRegions(t *testing.T) {
	for _, value := range []string{
		"2024-02-30T12:30Z", "2024-03-01T24:00Z", "2024-03-01T12:30:60Z", "2024-03-01T12:30:00+18:01", "2024-03-01T12:30:00+01:60",
		"2024-03-01T12:30:00+15:10:60", "2024-03-01T12:30+0300", "2024-03-01T12:30:00.1234567890Z", "2024-03-01T12:30[Europe/Paris]",
		"2024-03-01T12:30Z[Wrong/Zone]", "2024-03-01T12:30Z[Local]", "2024-03-01T12:30Z[../UTC]", "2024-03-01T12:30Z[UTC]tail",
		"2024-03-01T12:30Z[+19:00]", "2024-03-01T12:30Z[Europe/Paris][UTC]",
	} {
		if _, _, err := parseDate(value); err == nil {
			t.Errorf("accepted %q", value)
		}
	}
}
