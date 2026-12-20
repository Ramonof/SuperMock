package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var csvDistinctCases = []struct{ where, want string }{
	{"qty IS DISTINCT FROM stock", "bcd"},
	{"qty IS NOT DISTINCT FROM stock", "ae"},
	{"NOT qty IS NOT DISTINCT FROM stock", "bcd"},
	{"qty IS DISTINCT FROM NULL", "abd"},
	{"qty IS NOT DISTINCT FROM NULL", "ce"},
	{"qty is not distinct from 3", "ab"},
	{"qty IS DISTINCT FROM 3", "cde"},
	{"qty IS NOT DISTINCT FROM '{{request.query.missing}}'", "ce"},
	{"qty IS DISTINCT FROM '{{request.query.min}}'", "cde"},
	{"qty + 1 IS NOT DISTINCT FROM stock + 1", "ae"},
	{"qty / stock IS NULL", "cde"},
	{"qty / (stock - 1) IS NULL", "bcde"},
	{"(qty * 2) IS NOT NULL", "abd"},
	{"(qty + 1) IS NOT DISTINCT FROM NULL", "ce"},
	{"qty IS DISTINCT FROM stock + 1", "abcd"},
	{"(qty IS DISTINCT FROM stock) IS FALSE", "ae"},
	{"qty IS DISTINCT FROM stock AND id <> 'c'", "bd"},
	{"id IS NOT DISTINCT FROM '{{request.query.word}}'", ""},
}

func TestCSVNullSafeComparisons(t *testing.T) {
	tbl, err := (models.CSVSourceData{Contents: "id,qty,stock\na,3,3\nb,3,1\nc,,1\nd,1,\ne,,\n", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}, "stock": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?min=3&word=x%27%20OR%201=1", nil), "/")
	for _, tc := range csvDistinctCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "items", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		var got string
		for _, row := range f.selectRows(tbl, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s got %q, want %q", tc.where, got, tc.want)
		}
	}
	for _, where := range []string{"missing + 1 IS NULL", "id + 1 IS NOT DISTINCT FROM NULL", "qty IS DISTINCT FROM absent", "qty IS DISTINCT FROM 'invalid'"} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "items", Where: where})
		if err != nil || len(f.selectRows(tbl, meta).Rows) > 0 {
			t.Error(where, err)
		}
	}
	for _, where := range []string{"qty IS DISTINCT", "qty IS NOT DISTINCT FROM", "qty IS DISTINCT FROM NULLS BAD", "qty IS DISTINCT FROM SELECT", "qty IS DISTINCT FROM 2; DROP TABLE t", "qty = NULL", "qty IS DISTINCT FROM (1 + )"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "items", Where: where}); err == nil {
			t.Error("accepted", where)
		}
	}
}

func TestDatabaseNullSafeComparisons(t *testing.T) {
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?min=3&word=x%27%20OR%201=1", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(name string) string { return dbsource.QuoteIdentifier(driver, name) }
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + quote("id") + ",3 AS " + quote("qty") + ",3 AS " + quote("stock") + from
			for _, row := range []string{"'b',3,1", "'c',NULL,1", "'d',1,NULL", "'e',NULL,NULL"} {
				// Give NULL literals the type of the numeric table columns. Oracle
				// can push NULLIF into each branch of this inline UNION.
				if driver == "oracle" {
					row = strings.ReplaceAll(row, "NULL", "CAST(NULL AS NUMBER)")
				}
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			for _, tc := range csvDistinctCases {
				checkFilterRows(t, db, driver, data, meta, tc.where+" ORDER BY id", tc.want)
			}
		})
	}
}
