package models

import (
	"testing"
	"time"

	"SuperStub/internal/domain/models/datelocale"
)

func TestLocalizedZoneRoundTrip(t *testing.T) {
	for _, tc := range []struct{ locale, zone, utc string }{
		{"de-DE", "Europe/Berlin", "2024-10-27T00:30:00Z"},
		{"de-DE", "Europe/Berlin", "2024-10-27T01:30:00Z"},
		{"ru-RU", "Europe/Moscow", "2024-07-01T12:00:00Z"},
		{"fr-FR", "America/Los_Angeles", "2024-01-01T12:00:00Z"},
		{"fr-FR", "Australia/Lord_Howe", "2024-07-01T12:00:00Z"},
		{"ar-EG", "Asia/Kathmandu", "2024-07-01T12:00:00Z"},
		{"ne-NP", "Asia/Kathmandu", "2024-07-01T12:00:00Z"},
		{"fi-FI", "Asia/Kathmandu", "2024-07-01T12:00:00Z"},
		{"ja-JP", "Asia/Shanghai", "2024-07-01T12:00:00Z"},
	} {
		l, err := datelocale.Lookup(tc.locale)
		if err != nil {
			t.Fatal(err)
		}
		loc, err := time.LoadLocation(tc.zone)
		if err != nil {
			t.Fatal(err)
		}
		instant, err := time.Parse(time.RFC3339, tc.utc)
		if err != nil {
			t.Fatal(err)
		}
		for _, format := range []string{"yyyy-MM-dd HH:mm z", "zzzz yyyy-MM-dd HH:mm", "yyyy-MM-dd zzzz z HH:mm XXX"} {
			text, err := FormatTemplateDateLocale(instant.In(loc), format, l)
			if err != nil {
				t.Fatal(err)
			}
			parser, err := NewLocalizedDateParser(format, l)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := parser.Parse(text); err != nil || !got.Equal(instant) {
				t.Errorf("%v %q: %v (%v)", tc, text, got, err)
			}
		}
	}
}

func TestLocalizedZoneDisambiguation(t *testing.T) {
	de, _ := datelocale.Lookup("de")
	for _, tc := range []struct{ pattern, value, utc string }{
		{"z", "OEZ", ""},
		{"z XXX", "OEZ +02:00", "10:00"},
		{"XXX z", "+03:00 OEZ", "09:00"},
		{"z XXX", "OEZ +04:00", ""},
		{"z VV", "OEZ Europe/Athens", "10:00"},
		{"VV z", "Asia/Amman OEZ", "09:00"},
		{"z VV", "OEZ Africa/Johannesburg", ""},
		{"z VV", "MESZ Europe/Berlin", ""},
		{"z zzzz", "MEZ Mitteleuropäische Sommerzeit", ""},
		{"z zzzz", "MEZ Mitteleuropäische Normalzeit", "11:00"},
		{"z", "Mondzeit", ""},
		{"z", "GMT+19:00", ""},
		{"z", "GMT+05:45", "06:15"},
	} {
		p, err := compileLocalePattern("yyyy-MM-dd HH:mm "+tc.pattern, false, de)
		if err != nil {
			t.Fatal(err)
		}
		got, zoned, err := p.parse("2024-01-01 12:00 " + tc.value)
		if tc.utc == "" {
			if err == nil {
				t.Errorf("accepted %v as %v", tc, got)
			}
		} else if err != nil || !zoned || got.UTC().Format("15:04") != tc.utc {
			t.Errorf("%v: %v %v %v", tc, got, zoned, err)
		}
	}
}

func TestCSVLocalizedZoneOperands(t *testing.T) {
	data := CSVSourceData{
		Contents:    "date\n2024-10-27 02:30 MESZ\n2024-10-27 02:30 MEZ\n",
		ColumnTypes: CSVColumnTypes{"date": {Type: "DATETIME_TZ", Format: "yyyy-MM-dd HH:mm z", Locale: "de-DE"}},
	}
	table, err := data.Table()
	if err != nil {
		t.Fatal(err)
	}
	before := table.Cell(0, table.Rows[0][0])
	after := table.Cell(0, table.Rows[1][0])
	equivalent, err := table.Operand(0, "2024-10-27 01:30 UTC")
	if err != nil || before.Compare(after) >= 0 || after.Compare(equivalent) != 0 {
		t.Fatal(before, after, equivalent, err)
	}
	if _, err := table.Operand(0, "2024-10-27 02:30 OEZ"); err == nil {
		t.Fatal("accepted an ambiguous zone without an offset")
	}
}
