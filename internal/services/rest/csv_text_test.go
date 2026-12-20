package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var textFilterCases = []struct{ where, ids string }{
	{`LOWER(TRIM(name)) = LOWER({{request.query.q}})`, "ab"},
	{`upper(trim("name")) IN ('TEA',UPPER('cocoa'))`, "abc"},
	{`LOWER(name) LIKE 'te%'`, "b"},
	{`LOWER(TRIM(name)) NOT LIKE 'te%'`, "c"},
	{`lower(trim(name)) BETWEEN 'ta' AND 'tz'`, "ab"},
	{`upper(trim(name)) = upper(code)`, "ac"},
	{`code = LOWER(TRIM(name))`, "ac"},
	{`trim(name) IS NOT NULL`, "abc"},
	{`LTRIM(name) = 'Tea' AND id='a'`, "a"},
	{`RTRIM(name) = 'Cocoa'`, "c"},
	{`LOWER(TRIM(name)) IS NOT DISTINCT FROM LOWER({{request.query.missing}})`, ""},
	{`NOT (TRIM(name) = LOWER({{request.query.missing}}))`, ""},
	{`lower(trim(name)) = LOWER('T{{request.query.suffix}}')`, "ab"},
	{`LOWER(TRIM(name)) = 'tea' AND (name LIKE ' %' OR id='b')`, "ab"},
}

func TestTextFilterFunctions(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,name,code,qty\na, Tea,tea,1\nb,TEA ,other,2\nc,Cocoa ,cocoa,3", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=TEA&suffix=ea", nil), "/")
	for _, tc := range append(textFilterCases, struct{ where, ids string }{`NOT (LOWER(qty) = '1')`, ""}, struct{ where, ids string }{`NOT TRIM(typo) = '3'`, ""}) {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Errorf("%s: %v", tc.where, err)
			continue
		}
		var ids string
		for _, row := range f.selectRows(table, meta).Rows {
			ids += row[0]
		}
		if ids != tc.ids {
			t.Errorf("%s got %q want %q", tc.where, ids, tc.ids)
		}
	}
	for _, q := range []string{"LOWER() = 'x'", "UPPER(name,id)='x'", "UPPER('hello') = 'HELLO'", "LOWER(name) = UPPER()", "LOWER(name) = UPPER(code + 1)", "TRIM(qty)+1>1", "1+qty = LOWER(name)", "TRIM(SELECT name)='x'", "UPPER(name)=LOWER({{bad}})", strings.Repeat("UPPER(", 66) + "name" + strings.Repeat(")", 66) + "='a'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %.60s", q)
		}
	}
}

func TestDatabaseTextFilterFunctions(t *testing.T) {
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=TEA&suffix=ea", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(s string) string { return dbsource.QuoteIdentifier(driver, s) }
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + quote("id") + ", ' Tea' AS " + quote("name") + ", 'tea' AS " + quote("code") + from +
				" UNION ALL SELECT 'b','TEA ','other'" + from + " UNION ALL SELECT 'c','Cocoa ','cocoa'" + from + ") t"
			for _, tc := range textFilterCases {
				checkFilterRows(t, db, driver, data, meta, tc.where+" ORDER BY id", tc.ids)
			}
		})
	}
}

func TestTextFilterSnapshotNullAndUnicode(t *testing.T) {
	var table models.CSVTable
	for _, row := range []string{`{"id":"a","name":"  Чай  "}`, `{"id":"b","name":null}`, `{"id":"c","name":""}`, `{"id":"d","name":"\tЧай\t"}`} {
		if err := table.AppendJSONRow([]byte(row)); err != nil {
			t.Fatal(err)
		}
	}
	table, err := table.ForLocalFilter()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/", strings.NewReader(`{"label":"чАй"}`))
	meta := newRequestMetadata(req, "/")
	for query, want := range map[string]string{
		`UPPER(TRIM(name)) = UPPER({{jsonPath request.body '$.label'}})`: "a",
		`LOWER(name) IS NULL`: "b",
		`LOWER(TRIM(name)) IS NOT DISTINCT FROM {{request.query.absent}}`: "b",
		`TRIM(name) = ''`:                  "c",
		`LOWER(TRIM(name)) NOT IN ('чай')`: "cd",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: query})
		if err != nil {
			t.Fatal(err)
		}
		if err = f.prepareRequest(&meta, req); err != nil {
			t.Fatal(err)
		}
		var ids string
		for _, row := range f.selectRows(table, meta).Rows {
			ids += table.Cell(0, row[0]).Text()
		}
		if ids != want {
			t.Errorf("%s got %q want %q", query, ids, want)
		}
	}
}
