package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestExtractTemporalFilters(t *testing.T) {
	cases := []stringNumberCase{
		{`EXTRACT(YEAR FROM "sold at") = {{request.query.y}}`, "ab"},
		{`extract(month from "sold at") IN (1, 2)`, "ac"},
		{`EXTRACT(DAY FROM "sold at") BETWEEN 28 AND 29`, "a"},
		{`EXTRACT(HOUR FROM "sold at") * 60 + EXTRACT(MINUTE FROM "sold at") = 1439`, "a"},
		{`EXTRACT(SECOND FROM "sold at") = 7.125`, "b"},
		{`EXTRACT(SECOND FROM "sold at") > 7.125 AND EXTRACT(SECOND FROM "sold at") < 8`, "c"},
		{`EXTRACT(MONTH FROM "sold at") = EXTRACT(DAY FROM "sold at")`, "c"},
		{`EXTRACT(MINUTE FROM "sold at") IS NULL`, "d"},
		{`COALESCE(EXTRACT(YEAR FROM "sold at"), 2023) = 2023`, "cd"},
		{`ORDER BY EXTRACT(SECOND FROM "sold at") DESC NULLS LAST, id`, "acbd"},
	}
	times := []string{"2024-02-29 23:59:59.900000", "2024-12-31 00:05:07.125000", "2023-01-01 10:15:07.125001", ""}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?y=2024", nil), "/")
	t.Run("csv", func(t *testing.T) {
		raw := "id,sold at"
		for i, stamp := range times {
			raw += "\n" + string(rune('a'+i)) + "," + strings.Replace(stamp, " ", "T", 1)
		}
		table, err := (models.CSVSourceData{Contents: raw, ColumnTypes: models.CSVColumnTypes{"sold at": {Type: "DATETIME"}}}).Table()
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range cases {
			checkTemporalRows(t, table, meta, tc.query(), tc.ids)
		}
	})
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			var rows []string
			for i, stamp := range times {
				value, from := "NULL", ""
				if driver == "oracle" {
					from = " FROM dual"
				}
				if stamp != "" {
					switch driver {
					case "mysql":
						value = "CAST('" + stamp + "' AS DATETIME(6))"
					case "sqlserver":
						value = "CAST('" + stamp + "' AS datetime2(6))"
					default:
						value = "TIMESTAMP '" + stamp + "'"
					}
				}
				rows = append(rows, "SELECT '"+string(rune('a'+i))+"' AS "+dbsource.QuoteIdentifier(driver, "id")+", "+value+" AS "+dbsource.QuoteIdentifier(driver, "sold at")+from)
			}
			data := "(" + strings.Join(rows, " UNION ALL ") + ") t"
			for _, tc := range cases {
				checkFilterRows(t, db, driver, data, meta, tc.query(), tc.ids)
			}
		})
	}
}

func checkTemporalRows(t *testing.T, table models.CSVTable, meta requestMetadata, where, want string) {
	t.Helper()
	f, err := parseCSVFilter(&models.CSVBinding{Name: "events", Where: where})
	if err != nil {
		t.Fatal(where, err)
	}
	var got string
	for _, row := range f.selectRows(table, meta).Rows {
		got += row[0]
	}
	if got != want {
		t.Errorf("%s: got %q want %q", where, got, want)
	}
}

func TestExtractTemporalTypesAndGrammar(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,day,clock,local,zoned,label\na,29.02.2024,23:04:05.123456789,00:15+05:30,2025-01-01T00:15:00+05:30,2024-02-29\nb,,,,,", ColumnTypes: models.CSVColumnTypes{
		"day": {Type: "DATE", Format: "dd.MM.uuuu"}, "clock": {Type: "TIME"}, "local": {Type: "TIME_TZ"}, "zoned": {Type: "DATETIME_TZ"},
	}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"EXTRACT(DAY FROM day) = 29":                                       "a",
		"EXTRACT(SECOND FROM clock) = 5.123456789":                         "a",
		"EXTRACT(HOUR FROM local) = 0 AND EXTRACT(YEAR FROM zoned) = 2025": "a",
		"EXTRACT(HOUR FROM clock) IS NULL":                                 "b",
		"EXTRACT(YEAR FROM clock) IS NULL":                                 "",
		"COALESCE(EXTRACT(HOUR FROM day), 0) = 0":                          "",
		"NOT EXTRACT(DAY FROM missing) = 29":                               "",
		"EXTRACT(DAY FROM label) IS NULL":                                  "",
		"ORDER BY EXTRACT(YEAR FROM local)":                                "",
	} {
		checkTemporalRows(t, table, requestMetadata{}, where, want)
	}
	for _, bad := range []string{"EXTRACT()=1", "EXTRACT(FOO FROM d)=1", "EXTRACT(YEAR,d)=1", "EXTRACT(DAY FROM)=1", "EXTRACT(MONTH FROM d + 2)=1", "EXTRACT({{request.query.part}} FROM d)=1", "EXTRACT(YEAR FROM {{request.query.d}})=1", "EXTRACT(YEAR FROM d); DELETE FROM t", "ORDER BY EXTRACT(HOUR FROM d"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "events", Where: bad}); err == nil {
			t.Error("accepted", bad)
		}
	}
}
