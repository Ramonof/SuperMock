package models

import (
	"testing"
	"time"
)

func TestHTTPDateMatching(t *testing.T) {
	for value, stamp := range map[string]string{
		"Fri, 1 Mar 2024 12:30:00 +0200":  "2024-03-01T10:30:00Z",
		"fri, 1 mar 2024 12:30 gmt":       "2024-03-01T12:30:00Z",
		"1 Mar 2024 12:30:00 +03":         "2024-03-01T09:30:00Z",
		"1 Mar 2024 12:30:00 -0330":       "2024-03-01T16:00:00Z",
		"01 Mar 2024 12:30:00 -0000":      "2024-03-01T12:30:00Z",
		"Fri, 01 Mar 2024 00:30:00 +0100": "2024-02-29T23:30:00Z",
		"Friday, 01-Mar-24 12:30:00 GMT":  "2024-03-01T12:30:00Z",
		"Fri Mar  1 12:30:00 2024":        "2024-03-01T12:30:00Z",
	} {
		got, zoned, err := parseDate(value)
		if err != nil || !zoned || got.UTC().Format(time.RFC3339) != stamp {
			t.Errorf("%s: %v %v %v", value, got, zoned, err)
		}
	}
	for _, bad := range []string{"Thu, 1 Mar 2024 12:30 +0200", "Thu, 01 Mar 2024 12:30:00 GMT", "1 Mar 2024 12:30 +02:00", "1 Mar 2024 12:30 +1900", "1 Mar 2024 12:30 +0160", "1 Mar 2024 12:30 +013", "1 Mar 2024 12:30", "1 Mar 2024 12:30 EST", "1 Mar 2024 12:30 GMT garbage", "32 Mar 2024 12:30 GMT", "1 Jan 2024 24:01 GMT"} {
		if _, _, err := parseDate(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
