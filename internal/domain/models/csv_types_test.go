package models

import (
	"encoding/json"
	"testing"
)

func TestCSVTypedValuesUseExactNumbersAndTemporalOrdering(t *testing.T) {
	for _, tc := range []struct {
		kind, format, a, b, wantJSON string
		cmp                          int
	}{
		{"STRING", "", "001", "01", `"001"`, -1},
		{"DECIMAL", "", "+000.5000000000000000001", ".5", `0.5000000000000000001`, 1},
		{"DECIMAL", "", "1.e2", "100", "1.0e2", 0},
		{"INTEGER", "", "9007199254740993", "9007199254740992", "9007199254740993", 1},
		{"BOOLEAN", "", "TRUE", "false", "true", 1},
		{"DATE", "dd/MM/yyyy", "01/01/2025", "31/12/2024", `"01/01/2025"`, 1},
		{"TIME", "", "08:30", "12:30:00", `"08:30"`, -1},
		{"TIME_TZ", "HH:mm XXX", "08:30 +02:00", "06:30 Z", `"08:30 +02:00"`, 0},
		{"DATETIME", "", "2000-01-01T12:00:05", "2000-01-01T12:00:05.1", `"2000-01-01T12:00:05"`, -1},
		{"DATETIME_TZ", "", "2000-01-01T12:00:00+01:00[Europe/Paris]", "2000-01-01T11:00Z", `"2000-01-01T12:00:00+01:00[Europe/Paris]"`, 0},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			s := CSVSourceData{Contents: "x\n" + tc.a + "\n" + tc.b, ColumnTypes: CSVColumnTypes{"x": {Type: tc.kind, Format: tc.format}}}
			table, err := s.Table()
			if err != nil {
				t.Fatal(err)
			}
			v := table.Cell(0, tc.a)
			data, err := json.Marshal(v.JSON())
			if err != nil || string(data) != tc.wantJSON || v.Compare(table.Cell(0, tc.b)) != tc.cmp {
				t.Fatal(string(data), err, v)
			}
		})
	}
}

func TestCSVColumnValidation(t *testing.T) {
	for _, tc := range []struct{ column, kind, format, cell string }{
		{"missing", "STRING", "", "1"}, {"x", "MONEY", "", "1"}, {"x", "INTEGER", "", "1.5"},
		{"x", "DECIMAL", "", "1/2"}, {"x", "BOOLEAN", "", "1"}, {"x", "DATE", "", "2025-02-29"},
		{"x", "DATETIME", "", "2025-09-01T12:00Z"}, {"x", "TIME_TZ", "", "08:00"},
		{"x", "TIME", "HH:mm XXX", "08:00 Z"}, {"x", "INTEGER", "yyyy", "1"},
	} {
		s := CSVSourceData{Contents: "x\n" + tc.cell, ColumnTypes: CSVColumnTypes{tc.column: {Type: tc.kind, Format: tc.format}}}
		if _, err := s.Table(); err == nil {
			t.Fatal(tc)
		}
	}
}
