package models

import (
	"testing"
	"time"
)

func TestTemplateDateCalendarFields(t *testing.T) {
	date := time.Date(2023, 12, 31, 0, 7, 8, 9000000, time.FixedZone("NPT", 5*3600+45*60))
	for _, tc := range []struct{ format, want string }{
		{"G yyyy YY ww W F DDD u EEEE", "AD 2023 24 01 6 5 365 7 Sunday"},
		{"MM/dd/yy 'at' kk:K h:mm:ss.SSS a", "12/31/23 at 24:0 12:07:08.009 AM"},
		{"z Z X XX XXX 'o''clock'", "NPT +0545 +05 +0545 +05:45 o'clock"},
	} {
		got, err := FormatTemplateDate(date, tc.format)
		if err != nil || got != tc.want {
			t.Fatalf("%s: %q want %q, %v", tc.format, got, tc.want, err)
		}
	}
}

func TestTemplateWeekDateYearBoundaries(t *testing.T) {
	parser, err := NewTemplateDateParser("YYYY-'W'ww-u")
	if err != nil {
		t.Fatal(err)
	}
	for year := 2000; year < 2400; year++ {
		start := time.Date(year, 12, 20, 0, 0, 0, 0, time.UTC)
		for i := 0; i < 25; i++ {
			day := start.AddDate(0, 0, i)
			text, err := FormatTemplateDate(day, "YYYY-'W'ww-u")
			if err != nil {
				t.Fatal(err)
			}
			actual, err := parser.Parse(text)
			if err != nil || !actual.Equal(day) {
				t.Fatalf("%s -> %s -> %s (%v)", day, text, actual, err)
			}
		}
	}
	for _, tc := range []struct{ format, input, want string }{
		{"YYYY ww EEEE HH:mm XXX", "2024 01 Sunday 23:45 +02:00", "2023-12-31T23:45:00+02:00"},
		{"YYYY ww u", "2022 53 6", "2022-12-31T00:00:00Z"},
		{"yyyy-MM-dd YYYY ww u", "2023-12-31 2024 01 7", "2023-12-31T00:00:00Z"},
		{"yyyy ww E", "2024 09 Thu", "2024-02-29T00:00:00Z"},
		{"yyyy-MM-dd u", "2024-02-29 4", "2024-02-29T00:00:00Z"},
	} {
		p, err := NewTemplateDateParser(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Parse(tc.input)
		if err != nil || got.Format(time.RFC3339) != tc.want {
			t.Errorf("%s: %s %v", tc.input, got, err)
		}
	}
	for _, tc := range []struct{ format, input string }{
		{"YYYY ww u", "2024 53 1"}, {"YYYY ww u", "2024 00 1"}, {"YYYY ww u", "2024 01 8"},
		{"yyyy-MM-dd YYYY ww", "2023-12-31 2023 01"}, {"YYYY ww E u", "2024 01 Sun 1"},
		{"yyyy-MM-dd E u", "2024-02-29 Thu 3"}, {"yyyy MM YYYY ww u", "2024 02 2024 01 1"},
	} {
		p, err := NewTemplateDateParser(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Parse(tc.input); err == nil {
			t.Errorf("accepted %s -> %s", tc.input, got)
		}
	}
}
