package models

import (
	"testing"
	"time"
)

func TestJavaCalendarDatePatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern, input, want string
		zoned                bool
	}{
		{"EEE, d MMM yyyy hh:mm:ss a Z", "Thu, 29 Feb 2024 11:03:05 PM +0530", "2024-02-29T23:03:05+05:30", true},
		{"uuuu-DDD['T'HH:mm[:ss[.SSSSSS]]XXX]", "2024-060", "2024-02-29T00:00:00Z", false},
		{"uuuu-DDD['T'HH:mm[:ss[.SSSSSS]]XXX]", "2024-060T09:15:02.123456Z", "2024-02-29T09:15:02.123456Z", true},
		{"d MMMM yy 'at' H:m VV", "1 July 79 at 9:4 Europe/Berlin", "2079-07-01T09:04:00+02:00", true},
		{"yyyy 'Jan 2006''s' MM dd", "2024 Jan 2006's 02 29", "2024-02-29T00:00:00Z", false},
		{"yyyy/MM/dd HH:mm XXX VV", "2024/10/27 02:30 +01:00 Europe/Berlin", "2024-10-27T02:30:00+01:00", true},
	} {
		p, err := compileDatePattern(tc.pattern)
		if err != nil {
			t.Fatal(tc, err)
		}
		got, z, err := p.parse(tc.input)
		if err != nil || z != tc.zoned || got.Format(time.RFC3339Nano) != tc.want {
			t.Errorf("%s %s: %v %v %v", tc.pattern, tc.input, got, z, err)
		}
	}
	for _, tc := range []struct{ pattern, input string }{
		{"EEE yyyy/MM/dd", "Fri 2024/02/29"}, {"yyyy/MM/dd", "2023/02/29"},
		{"yyyy/MM/dd XXX", "2024/02/29 +22:60"}, {"yyyy/MM/dd VV", "2024/02/29 Unknown/Zone"},
		{"yyyy/MM/dd XXX VV", "2024/07/01 +01:00 Europe/Berlin"},
	} {
		p, err := compileDatePattern(tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := p.parse(tc.input); err == nil {
			t.Errorf("accepted %v", tc)
		}
	}
	for _, pattern := range []string{"yyyy-MM-dd 'oops", "yyyy-MM-dd[", "yyyy-MM-dd]", "yyyy-MM-dd j"} {
		if _, err := compileDatePattern(pattern); err == nil {
			t.Errorf("accepted %q", pattern)
		}
	}
}

func TestActualFormatLocalizedWeekDates(t *testing.T) {
	for _, tc := range []struct{ format, value, want string }{
		{"YYYY-'W'ww-e", "2024-W01-1", "2023-12-31"},
		{"YY-ww-ee", "24-01-02", "2024-01-01"},
		{"YYYY-w-ccc", "2022-53-Sat", "2022-12-31"},
		{"YYYY-w-eeee", "2024-9-Thursday", "2024-02-29"},
		{"uuuu-MM-W-c", "2024-02-5-5", "2024-02-29"},
		{"YYYY-ww-e", "2024-53-7", "2024-12-28"},
		{"uuuu-MM-W-e", "2024-02-1-1", "2024-01-28"},
		{"uuuu-MM-W-e", "2024-02-0-1", "2024-01-21"},
		{"uuuu-MM-W-e", "2023-12-6-7", "2024-01-06"},
		{"uuuu-MM-dd e", "2024-03-01 6", "2024-03-01"},
	} {
		p, err := compileDatePattern(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := p.parse(tc.value)
		if err != nil || got.Format(time.DateOnly) != tc.want {
			t.Errorf("%s -> %v %v", tc.value, got, err)
		}
	}
	for _, tc := range []struct{ format, value string }{
		{"YYYY-ww-e", "2024-01-0"}, {"YYYY-ww-e", "2024-01-8"},
		{"YYYY-ww", "2024-01"}, {"YYYY-ww-e", "2024-54-1"}, {"uuuu-MM-W-e", "2024-02-7-1"}, {"uuuu-w-e", "2024-01-1"},
	} {
		p, err := compileDatePattern(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := p.parse(tc.value); err == nil {
			t.Errorf("accepted %s for %s", tc.value, tc.format)
		}
	}
	p, err := NewTemplateDateParser("YYYY-'W'ww-e")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Parse("2024-W01-1"); err != nil || got.Format(time.DateOnly) != "2023-12-31" {
		t.Errorf("response week date: %v %v", got, err)
	}
	if _, err := FormatTemplateDate(time.Now(), "YYYY-'W'ww-e"); err == nil {
		t.Error("accepted an input-only weekday in a date output pattern")
	}
	p, err = NewTemplateDateParser("yyyy ccc")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Parse("2024 Thu"); err == nil {
		t.Errorf("accepted incomplete calendar date %v", got)
	}
}

func TestActualFormatClockHours(t *testing.T) {
	for _, tc := range []struct{ pattern, input, want string }{
		{"kk:mm", "24:45", "00:45"}, {"kk:mm", "00:45", "00:45"}, {"k:mm", "5:03", "05:03"},
		{"KK:mm a", "00:45 PM", "12:45"}, {"K:mm a", "0:23 AM", "00:23"}, {"K:mm a", "11:59 PM", "23:59"},
		{"kk:mm HH", "24:45 00", "00:45"}, {"kk:mm HH", "24:45 01", ""}, {"kk:mm", "4:15", ""},
		{"k:mm", "25:00", ""}, {"K:mm a", "12:01 PM", ""}, {"KK:mm a", "0:03 PM", ""}, {"K:mm", "3:03", ""},
	} {
		p, err := compileDatePattern("uuuu-MM-dd " + tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := p.parse("2024-02-29 " + tc.input)
		if tc.want == "" {
			if err == nil {
				t.Errorf("%s accepted %s", tc.pattern, tc.input)
			}
			continue
		}
		if err != nil || got.Format("2006-01-02 15:04") != "2024-02-29 "+tc.want {
			t.Errorf("%s %s got %v %v", tc.pattern, tc.input, got, err)
		}
	}
	for _, bad := range []string{"kkk", "KKK"} {
		if _, err := compileDatePattern("uuuu-MM-dd " + bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestActualFormatSecondOffsets(t *testing.T) {
	for _, tc := range []struct{ pattern, value, utc string }{
		{"XXXX", "Z", "12:00:00"}, {"XXXX", "+023015", "09:29:45"}, {"xxxx", "-023015", "14:30:15"},
		{"XXXXX", "+02:30:15", "09:29:45"}, {"xxxxx", "+02:30", "09:30:00"}, {"ZZZZZ", "Z", "12:00:00"}, {"ZZZZZ", "-00:00:45", "12:00:45"},
		{"XXXXX", "+18:00:00", "18:00:00"}, {"XXXXX", "-18:00:01", ""}, {"XXXX", "+180001", ""}, {"xxxx", "Z", ""}, {"xxxxx", "Z", ""},
		{"XXXX", "+02:30:15", ""}, {"XXXXX", "+023015", ""}, {"XXXXX", "+02:60:00", ""}, {"XXXXX", "+00:00:60", ""}, {"XXXXX", "+00:00:1", ""},
		{"XXXXX XXX", "+02:30:01 +02:30", ""}, {"XXXXX VV", "+01:00:01 Europe/Berlin", ""}, {"XXXXX VV", "+01:00:00 Europe/Berlin", "11:00:00"},
	} {
		p, err := compileDatePattern("uuuu-MM-dd HH:mm " + tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		got, z, err := p.parse("2024-02-29 12:00 " + tc.value)
		if tc.utc == "" {
			if err == nil {
				t.Errorf("accepted %v", tc)
			}
			continue
		}
		if err != nil || !z || got.UTC().Format("15:04:05") != tc.utc {
			t.Errorf("%v got %v %v", tc, got, err)
		}
	}
	for _, token := range []string{"XXXXXX", "xxxxxx", "ZZZZZZ"} {
		if _, err := compileDatePattern("uuuu-MM-dd " + token); err == nil {
			t.Error(token)
		}
	}
	if _, err := NewTemplateDateParser("yyyy-MM-dd XXXX"); err == nil {
		t.Error("accepted four X in a response template")
	}
}

func TestCSVSecondOffsetsAndLegacyZones(t *testing.T) {
	for _, tc := range []struct{ pattern, raw, other string }{
		{"uuuu-MM-dd HH:mm:ss XXXXX", "2024-02-29 12:00:45 +02:00:45", "2024-02-29 10:00:00 Z"},
		{"yyyy-MM-dd HH:mm:ss ZZZZZ", "2024-02-29 12:00:00 +0200", "2024-02-29 10:00:00 UTC"},
	} {
		src := CSVSourceData{Contents: "stamp\n" + tc.raw, ColumnTypes: CSVColumnTypes{"stamp": {Type: "DATETIME_TZ", Format: tc.pattern}}}
		table, err := src.Table()
		if err != nil {
			t.Fatal(err)
		}
		operand, err := table.Operand(0, tc.other)
		if err != nil || table.Cell(0, tc.raw).Compare(operand) != 0 {
			t.Fatal(tc, err)
		}
	}
}

func TestNumericTimeFields(t *testing.T) {
	for _, tc := range []struct{ pattern, value, want string }{
		{"A", "0", "00:00:00"}, {"A", "86399999", "23:59:59.999"}, {"AAAA", "0123", "00:00:00.123"},
		{"N", "86399999999999", "23:59:59.999999999"}, {"N", "1", "00:00:00.000000001"},
		{"HH:mm:ss n", "12:34:56 45", "12:34:56.000000045"}, {"HH:mm:ss.S n", "12:34:56.4 400000000", "12:34:56.4"},
		{"A n", "123 123000001", "00:00:00.123000001"}, {"N A", "123000001 123", "00:00:00.123000001"},
		{"A HH:mm:ss.SSSSSS", "43200123 12:00:00.123001", "12:00:00.123001"},
		{"A hh:mm:ss a", "43200123 12:00:00 PM", "12:00:00.123"},
		{"A", "86400000", ""}, {"N", "86400000000000", ""}, {"N", "9999999999999999999", ""}, {"n", "1000000000", ""},
		{"AAAA", "123", ""}, {"AAA", "-10", ""}, {"NN", "1", ""}, {"N n", "1000000001 2", ""},
		{"N SSS", "123000001 123", ""}, {"A N", "124 123000001", ""}, {"A mm", "123 01", ""},
		{"A hh a", "43200000 12 AM", ""}, {"A HH", "43200000 00", ""}, {"N ss", "1 59", ""},
		{"A n", "123 999999999", ""}, {"S n", "4 4", ""}, {"HH:mm:ss", "23:60:00", ""}, {"HH:mm:ss", "23:59:60", ""},
	} {
		p, err := compileDatePattern("uuuu-MM-dd " + tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := p.parse("2024-02-29 " + tc.value)
		if tc.want == "" {
			if err == nil {
				t.Errorf("accepted %v as %v", tc, got)
			}
			continue
		}
		if err != nil || got.Format("15:04:05.999999999") != tc.want {
			t.Errorf("%v got %v %v", tc, got, err)
		}
	}
	for _, pattern := range []string{"A", "N", "n"} {
		if _, err := NewTemplateDateParser(pattern); err == nil {
			t.Errorf("template accepted %s", pattern)
		}
	}
	if _, err := compileDatePattern("uuuu-MM-dd NNNNNNNNNNNNNNNNNNNN"); err == nil {
		t.Error("accepted 20 digits")
	}
}

func TestCSVNanoOfDayOrder(t *testing.T) {
	src := CSVSourceData{Contents: "clock\n43200000000001\n43200000000000", ColumnTypes: CSVColumnTypes{"clock": {Type: "TIME", Format: "N"}}}
	table, err := src.Table()
	if err != nil {
		t.Fatal(err)
	}
	first, second := table.Cell(0, table.Rows[0][0]), table.Cell(0, table.Rows[1][0])
	if first.Compare(second) <= 0 || first.instant.Sub(second.instant) != time.Nanosecond {
		t.Fatal(first, second)
	}
	if _, err = table.Operand(0, "86400000000000"); err == nil {
		t.Fatal("accepted overflow")
	}
}
