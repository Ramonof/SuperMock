package models

import (
	"testing"
	"time"
)

func TestCSVCalendarFormats(t *testing.T) {
	for _, tc := range []struct{ kind, format, raw, want string }{
		{"DATE", "YYYY-'W'ww-u", "2024-W01-7", "2023-12-31T00:00:00Z"},
		{"DATE", "yyyy-MM F EEEE", "2024-02 5 Thursday", "2024-02-29T00:00:00Z"},
		{"DATE", "yyyy-MM-dd EEEEEE", "2024-02-29 Thursday", "2024-02-29T00:00:00Z"},
		{"TIME", "kk:mm", "24:15", "2000-01-01T00:15:00Z"},
		{"TIME_TZ", "K:mm a XXX", "0:15 PM +02:00", "2000-01-01T12:15:00+02:00"},
		{"DATETIME_TZ", "yyyy-MM-dd kk:mm:ss.S z", "2024-02-29 23:59:05.9 PST", "2024-02-29T23:59:05.009-08:00"},
		{"DATETIME", "uuuu-MM-dd'T'HH:mm[:ss.S]", "2024-02-29T23:59:05.9", "2024-02-29T23:59:05.9Z"},
		{"DATE", "uuuu-MM-dd", "2024-02-29", "2024-02-29T00:00:00Z"},
	} {
		src := CSVSourceData{Contents: "stamp\n" + tc.raw, ColumnTypes: CSVColumnTypes{"stamp": {Type: tc.kind, Format: tc.format}}}
		table, err := src.Table()
		if err != nil {
			t.Errorf("%s: %v", tc.format, err)
			continue
		}
		v := table.Cell(0, tc.raw)
		if got := v.instant.Format(time.RFC3339Nano); got != tc.want {
			t.Errorf("%s: got %s want %s", tc.format, got, tc.want)
		}
		if operand, err := table.Operand(0, tc.raw); err != nil || operand.Compare(v) != 0 || v.JSON() != tc.raw {
			t.Fatal(tc, err, v)
		}
	}
}

func TestCSVCalendarRejectsInvalidClockAndWeekFields(t *testing.T) {
	for _, tc := range []struct{ kind, format, raw string }{
		{"TIME", "kk:mm", "00:30"},
		{"TIME", "K:mm a", "12:30 AM"},
		{"DATE", "yyyy-MM-dd u", "2024-02-29 5"},
		{"DATE", "yyyy-MM F EEEE", "2024-02 6 Thursday"},
		{"DATE", "yyyy-MM-dd[", "2024-02-29["},
		{"DATE", "yyyy-MM-dd j", "2024-02-29 2"},
	} {
		src := CSVSourceData{Contents: "stamp\n" + tc.raw, ColumnTypes: CSVColumnTypes{"stamp": {Type: tc.kind, Format: tc.format}}}
		if _, err := src.Table(); err == nil {
			t.Errorf("accepted %v", tc)
		}
	}
}
