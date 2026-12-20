package rest

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var textOrderCases = []struct{ query, ids string }{
	{`ORDER BY LOWER(TRIM("display name")) ASC NULLS LAST, id DESC`, "cbad"},
	{`ORDER BY upper( ltrim( rtrim("display name") ) ) DESC NULLS FIRST, id`, "dabc"},
	{`ORDER BY LOWER(TRIM("display name")) NULLS LAST, id DESC LIMIT {{request.query.size}} OFFSET 1`, "ba"},
	{`TRIM("display name") IS NOT NULL ORDER BY UPPER(TRIM("display name")), id`, "bca"},
}

func TestTextOrder(t *testing.T) {
	var table models.CSVTable
	for _, raw := range []string{`{"id":"a","display name":" Zebra"}`, `{"id":"b","display name":"tea "}`, `{"id":"c","display name":"Tea"}`, `{"id":"d","display name":null}`} {
		if err := table.AppendJSONRow([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	table, err := table.ForLocalFilter()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?size=2", nil), "/")
	for _, tc := range textOrderCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.query})
		if err != nil {
			t.Errorf("%s: %v", tc.query, err)
			continue
		}
		id := slices.Index(table.Columns, "id")
		var ids string
		for _, row := range f.selectRows(table, meta).Rows {
			ids += table.Cell(id, row[id]).Text()
		}
		if ids != tc.ids {
			t.Errorf("%s got %q want %q", tc.query, ids, tc.ids)
		}
	}
}

func TestTextOrderCSV(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,name,qty\na, Zebra,2\nb,tea ,1\nc,Tea,3", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"LOWER(TRIM(name))": "bca", "UPPER(TRIM(name)), qty DESC": "cba", "LOWER(qty)": "", "LOWER(typo)": ""} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "ORDER BY " + key})
		if err != nil {
			t.Fatal(err)
		}
		var ids string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			ids += row[0]
		}
		if ids != want || table.Rows[0][1] != " Zebra" {
			t.Errorf("%s got %q want %q", key, ids, want)
		}
	}
	for _, key := range []string{"LOWER()", "TRIM(name, id)", "RANDOM(name)", "UPPER('abc')", "LOWER({{request.query.key}})", "LOWER(name) ASCLIMIT 1", "LOWER(name); SELECT 1", strings.Repeat("TRIM(", 65) + "name" + strings.Repeat(")", 65)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "ORDER BY " + key}); err == nil {
			t.Errorf("accepted %.60s", key)
		}
	}
}

func TestDatabaseTextOrder(t *testing.T) {
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?size=2", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + dbsource.QuoteIdentifier(driver, "id") + ", ' Zebra' AS " + dbsource.QuoteIdentifier(driver, "display name") + from +
				" UNION ALL SELECT 'b','tea '" + from + " UNION ALL SELECT 'c','Tea'" + from + " UNION ALL SELECT 'd',NULL" + from + ") t"
			for _, tc := range textOrderCases {
				checkFilterRows(t, db, driver, data, meta, tc.query, tc.ids)
			}
		})
	}
}
