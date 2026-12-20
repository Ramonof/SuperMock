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

func TestTemplateWeekOfMonth(t *testing.T) {
	for _, format := range []string{"yyyy-MM W u", "yyyy-MMMM F EEEE", "yyyy-MM W F u"} {
		p, err := NewTemplateDateParser(format)
		if err != nil {
			t.Fatal(err)
		}
		end := time.Date(2029, 1, 1, 0, 0, 0, 0, time.UTC)
		for day := time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC); day.Before(end); day = day.AddDate(0, 0, 1) {
			value, err := FormatTemplateDate(day, format)
			if err != nil {
				t.Fatal(err)
			}
			got, err := p.Parse(value)
			if err != nil || got != day {
				t.Fatalf("%s %s -> %s (%v)", day, value, got, err)
			}
		}
	}
	for _, tc := range []struct{ format, input string }{
		{"yyyy-MM W E", "2024-02 1 Sun"}, {"yyyy-MM F E", "2024-02 5 Fri"},
		{"yyyy-MM W F u", "2024-02 5 4 4"}, {"yyyy-MM-dd F", "2024-02-29 4"},
		{"yyyy W E", "2024 1 Sun"}, {"yyyy-MM F", "2024-02 6"},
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

func TestTemplateDateDefaults(t *testing.T) {
	for _, tc := range []struct{ format, input, want string }{
		{"kk:mm", "24:15", "1970-01-01 00:15"}, {"K:mm a", "0:15 PM", "1970-01-01 12:15"},
		{"yyyy-MM", "2024-02", "2024-02-01 00:00"}, {"MM-dd", "02-28", "1970-02-28 00:00"},
		{"yyyy", "2000", "2000-01-01 00:00"}, {"d", "31", "1970-01-31 00:00"}, {"D", "365", "1970-12-31 00:00"},
		{"EEEE", "Wednesday", "1970-01-07 00:00"}, {"u", "7", "1970-01-04 00:00"},
		{"yyyy W E", "2024 1 Mon", "2024-01-01 00:00"}, {"MMMM F E", "February 2 Mon", "1970-02-09 00:00"},
	} {
		p, err := NewTemplateDateParser(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		got, err := p.Parse(tc.input)
		if err != nil || got.Format("2006-01-02 15:04") != tc.want {
			t.Errorf("%s -> %s %v", tc.input, got, err)
		}
	}
	for _, tc := range []struct{ format, input string }{{"MM-dd", "02-29"}, {"MM", "00"}, {"D", "366"}, {"d", "0"}, {"MM W E", "02 6 Sun"}} {
		p, err := NewTemplateDateParser(tc.format)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := p.Parse(tc.input); err == nil {
			t.Errorf("accepted %s as %s", tc.input, got)
		}
	}
	// Actual-format matchers use a separate grammar and still require a full date.
	p, err := compileDatePattern("HH:mm")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.parse("12:00"); err == nil {
		t.Error("matcher accepted an incomplete date")
	}
}

func TestTemplatePaddedNumericFieldsRoundTrip(t *testing.T) {
	instant := time.Date(2024, 2, 29, 0, 7, 8, 9000000, time.UTC)
	for _, format := range []string{
		"yyyyyy-MM-ddd HHH:mmm:sss.SSSSSS",
		"yyy-DDDDD kkk KKK hhh a mmm sss SSSS",
		"YYYYY-'W'www-uuu HHHmmmsssSSSSSS",
		"yyyy-MM-dd WWW FFF uuu HH:mm:ss.SSSSS",
	} {
		rendered, err := FormatTemplateDate(instant, format)
		if err != nil {
			t.Fatal(err)
		}
		p, err := NewTemplateDateParser(format)
		if err != nil {
			t.Fatal(format, err)
		}
		got, err := p.Parse(rendered)
		if err != nil || !got.Equal(instant) {
			t.Errorf("%s: %s => %v (%v)", format, rendered, got, err)
		}
	}
	p, err := NewTemplateDateParser("yyy-MM-dd")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := p.Parse("044-03-15"); err != nil || got.Year() != 44 {
		t.Fatal(got, err)
	}
}

func TestTemplatePaddingNeverDiscardsSignificantDigits(t *testing.T) {
	for format, value := range map[string]string{"yyyyy-MM-dd": "12024-02-29", "HHH:mm": "124:00", "DDD": "367", "ss.SSSSSS": "02.001000", "yyyy-DDDD": "2024-1366"} {
		p, err := NewTemplateDateParser(format)
		if err != nil {
			t.Fatal(format, err)
		}
		if got, err := p.Parse(value); err == nil {
			t.Errorf("accepted %s as %v", value, got)
		}
	}
	p, err := compileDatePattern("uuuu-MM-dd HH:mm:ss.SSSSSS")
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := p.parse("2024-02-29 00:00:00.000009")
	if err != nil || got.Nanosecond() != 9000 {
		t.Fatal(got, err)
	}
}
