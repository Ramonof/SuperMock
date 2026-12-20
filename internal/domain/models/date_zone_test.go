package models

import (
	"testing"
	"time"
)

func TestEnglishZonesRoundTripAcrossDST(t *testing.T) {
	for _, tc := range []struct {
		zone        string
		month       time.Month
		short, long string
	}{
		{"America/Los_Angeles", 1, "PST", "Pacific Standard Time"},
		{"America/Los_Angeles", 7, "PDT", "Pacific Daylight Time"},
		{"Europe/Moscow", 7, "MSK", "Moscow Standard Time"},
		{"Asia/Kolkata", 7, "IST", "India Standard Time"},
		{"Asia/Dubai", 7, "GMT+04:00", "Gulf Standard Time"},
		{"Asia/Shanghai", 7, "GMT+08:00", "China Standard Time"},
		{"UTC", 7, "UTC", "Coordinated Universal Time"},
	} {
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		d := time.Date(2026, tc.month, 1, 10, 25, 0, 0, loc)
		got, err := FormatTemplateDate(d, "z/zzzz")
		if err != nil || got != tc.short+"/"+tc.long {
			t.Fatal(got, err)
		}
		for _, pattern := range []string{"yyyy-MM-dd HH:mm z", "yyyy-MM-dd HH:mm zzzz"} {
			text, err := FormatTemplateDate(d, pattern)
			if err != nil {
				t.Fatal(err)
			}
			p, err := NewTemplateDateParser(pattern)
			if err != nil {
				t.Fatal(err)
			}
			back, err := p.Parse(text)
			if err != nil || !back.Equal(d) {
				t.Fatal(text, back, d, err)
			}
		}
	}
}

func TestDateZoneParsing(t *testing.T) {
	for _, tc := range []struct {
		pattern, value string
		minutes        int
	}{
		{"z", "GMT+5:45", 345}, {"zzz", "-0330", -210}, {"Z", "PDT", -420}, {"zzzz", "Eastern Standard Time", -300},
		{"zzz", "UTC", 0}, {"Z", "GMT-00:30", -30}, {"z XXX", "CET +01:00", 60},
	} {
		p, err := NewTemplateDateParser("yyyy-MM-dd " + tc.pattern)
		if err != nil {
			t.Fatal(err)
		}
		d, err := p.Parse("2024-06-20 " + tc.value)
		_, offset := d.Zone()
		if err != nil || offset != tc.minutes*60 {
			t.Fatal(tc, d, err)
		}
	}
	p, err := compileDatePattern("yyyy-MM-dd HH:mm zzzz")
	if err != nil {
		t.Fatal(err)
	}
	d, z, err := p.parse("2024-01-01 22:00 Pacific Standard Time")
	if err != nil || !z || d.UTC().Format(time.RFC3339) != "2024-01-02T06:00:00Z" {
		t.Fatal(d, z, err)
	}
	for _, invalid := range []string{"North Pole Time", "GMT+19:00", "GMT+3:60", "GMT+0350", "XYZ", "Local"} {
		if _, _, err := p.parse("2024-01-01 22:00 " + invalid); err == nil {
			t.Fatal(invalid)
		}
	}
	conflict, err := NewTemplateDateParser("yyyy-MM-dd z XXX")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conflict.Parse("2024-01-01 MSK +04:00"); err == nil {
		t.Fatal("accepted inconsistent offsets")
	}
}

func TestTextZoneRegionMatchingAndCSV(t *testing.T) {
	for _, compile := range []func(string) (*datePattern, error){compileDatePattern, func(s string) (*datePattern, error) { return compileCSVDatePattern(s, nil) }} {
		for _, field := range []string{"z", "zz", "zzz", "zzzz"} {
			p, err := compile("yyyy-MM-dd HH:mm " + field)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct{ input, want string }{
				{"2024-07-15 10:15 America/New_York", "2024-07-15T14:15:00Z"},
				{"2024-01-15 10:15 America/New_York", "2024-01-15T15:15:00Z"},
				{"2024-07-15 10:15 Asia/Kathmandu", "2024-07-15T04:30:00Z"},
				{"2024-07-15 10:15 America/Argentina/Buenos_Aires", "2024-07-15T13:15:00Z"},
			} {
				got, zoned, err := p.parse(tc.input)
				if err != nil || !zoned || got.UTC().Format(time.RFC3339) != tc.want {
					t.Error(field, tc, got, err)
				}
			}
		}
		p, err := compile("yyyy-MM-dd HH:mm z XXX")
		if err != nil {
			t.Fatal(err)
		}
		for _, bad := range []string{"Europe/Paris +01:00", "Europe/Unknown +02:00", "Europe/../Paris +02:00", "Europe//Paris +02:00"} {
			if _, _, err := p.parse("2024-07-15 10:15 " + bad); err == nil {
				t.Error("accepted", bad)
			}
		}
	}
}

func TestEnglishFullZoneUsesRegionRules(t *testing.T) {
	p, err := NewTemplateDateParser("yyyy-MM-dd HH:mm zzzz")
	if err != nil {
		t.Fatal(err)
	}
	for input, want := range map[string]string{
		"2024-01-15 08:00 Pacific Standard Time": "2024-01-15T08:00:00-08:00",
		"2024-07-15 08:00 Pacific Standard Time": "2024-07-15T08:00:00-07:00",
		"2024-03-10 02:15 Pacific Time":          "2024-03-10T03:15:00-07:00",
		"2024-11-03 01:15 Pacific Daylight Time": "2024-11-03T01:15:00-07:00",
		"2024-07-15 08:00 gulf standard time":    "2024-07-15T08:00:00+04:00",
	} {
		got, err := p.Parse(input)
		if err != nil || got.Format(time.RFC3339) != want {
			t.Errorf("%s: %v %v", input, got, err)
		}
	}
	for _, name := range []string{"StX Pierre & Miquelon Daylight Time", "No Such Standard Time", "Pacific Time UTC"} {
		if _, err := p.Parse("2024-01-01 08:00 " + name); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
