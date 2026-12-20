package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var csvTruthCases = []struct{ where, want string }{
	{"active IS TRUE", "a"},
	{"active is not true", "bc"},
	{`"active" IS FALSE`, "b"},
	{"active IS NOT FALSE", "ac"},
	{"active IS UNKNOWN", "c"},
	{"active IS NOT UNKNOWN", "ab"},
	{"NOT active IS TRUE", "bc"},
	{"(qty >= 2) IS FALSE", "b"},
	{"(qty >= 2) IS NOT FALSE", "ac"},
	{"(qty > 0 AND active IS NOT TRUE) IS UNKNOWN", "c"},
	{"qty IN (3, NULL) IS UNKNOWN", "bc"},
	{"(qty > '{{request.query.min}}') IS TRUE OR active IS UNKNOWN", "ac"},
	{"(qty > '{{request.query.min}}') IS UNKNOWN", "c"},
	{"(qty > '{{request.query.missing}}') IS NOT FALSE", "abc"},
	{"(active IS UNKNOWN OR qty < 2) IS FALSE", "a"},
	{"NOT (qty BETWEEN 1 AND 3) IS UNKNOWN", "ab"},
}

func TestCSVTruthPredicates(t *testing.T) {
	tbl, err := (models.CSVSourceData{Contents: "id,active,qty\na,true,3\nb,false,1\nc,,\n", ColumnTypes: models.CSVColumnTypes{"active": {Type: "BOOLEAN"}, "qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?min=2", nil), "/")
	for _, tc := range csvTruthCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		var got string
		for _, row := range f.selectRows(tbl, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.where, got, tc.want)
		}
	}
	for _, bad := range []string{"active IS", "active IS YES", "active IS 'TRUE'", "active IS NOT UNKNOWNx", "active IS TRUE FALSE", "active IS TRUE; SELECT 1", strings.Repeat("(", 14) + "qty = 1" + strings.Repeat(") IS UNKNOWN", 14)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestJournalTruthUsesSnapshotAndJSONPath(t *testing.T) {
	tbl, err := (models.CSVSourceData{Contents: "id,active\nx,true\ny,\n", ColumnTypes: models.CSVColumnTypes{"active": {Type: "BOOLEAN"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `active IS NOT TRUE AND (id = '{{jsonPath request.body "$.sku"}}') IS TRUE`})
	if err != nil {
		t.Fatal(err)
	}
	m := journalCSV{filter: f, table: tbl}
	if !m.NeedsRequestBody() {
		t.Fatal("missed nested JSONPath")
	}
	for body, want := range map[string]bool{`{"sku":"x"}`: false, `{"sku":"y"}`: true, `{}`: false} {
		got, err := m.MatchRecord(context.Background(), models.RestRequestLog{RequestBody: &body})
		if err != nil || got != want {
			t.Error(body, got, err)
		}
	}
}

func TestDatabaseTruthPredicates(t *testing.T) {
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?min=2", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(name string) string { return dbsource.QuoteIdentifier(driver, name) }
			from, yes, no := "", "1", "0"
			if driver == "oracle" {
				from = " FROM dual"
			}
			if driver == "postgresql" {
				yes, no = "TRUE", "FALSE"
			}
			data := "(SELECT 'a' AS " + quote("id") + "," + yes + " AS " + quote("active") + ",3 AS " + quote("qty") + from + " UNION ALL SELECT 'b'," + no + ",1" + from + " UNION ALL SELECT 'c',NULL,NULL" + from + ") t"
			for _, tc := range csvTruthCases {
				f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database", Where: tc.where + " ORDER BY id"})
				if err != nil {
					t.Fatal(tc.where, err)
				}
				s := f.databaseSelection(meta, driver, "stock")
				rows, err := db.Query("SELECT t."+quote("id")+" FROM "+data+s.Clause, s.Args...)
				if err != nil {
					t.Fatal(s.Clause, err)
				}
				var got string
				for rows.Next() {
					var id string
					if err := rows.Scan(&id); err != nil {
						rows.Close()
						t.Fatal(err)
					}
					got += id
				}
				rows.Close()
				if rows.Err() != nil || got != tc.want {
					t.Errorf("%s: got %q, want %q (%v)", s.Clause, got, tc.want, rows.Err())
				}
			}
		})
	}
}
