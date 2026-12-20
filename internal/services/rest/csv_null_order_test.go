package rest

import (
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var csvNullOrderCases = []struct{ where, want string }{
	{"ORDER BY qty NULLS FIRST, id", "bdaec"},
	{"ORDER BY qty DESC NULLS LAST, id", "caebd"},
	{"ORDER BY qty ASC NULLS LAST, id DESC", "eacdb"},
	{"ORDER BY qty DESC NULLS FIRST, id", "bdcae"},
	{"ORDER BY qty NULLS FIRST, score DESC NULLS LAST, id", "dbeac"},
	{`ORDER BY "qty" desc nulls last, score nulls first, id LIMIT 3 OFFSET 1`, "aeb"},
}

func TestCSVNullOrdering(t *testing.T) {
	tbl, err := (models.CSVSourceData{Contents: "id,qty,score\na,1,\nb,,\nc,2,1\nd,,2\ne,1,3\n", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}, "score": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range csvNullOrderCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		var got string
		for _, row := range f.selectRows(tbl, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.where, got, tc.want)
		}
	}
	for _, bad := range []string{"qty NULLS", "qty FIRST", "qty NULLS FIRST DESC", "qty NULLS FIRST NULLS LAST", "qty NULLS LASTLY", "qty NULLS LAST; SELECT 1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "ORDER BY " + bad}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestDatabaseNullOrdering(t *testing.T) {
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(name string) string { return dbsource.QuoteIdentifier(driver, name) }
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + quote("id") + ",1 AS " + quote("qty") + ",NULL AS " + quote("score") + from
			for _, row := range []string{"'c',2,1", "'b',NULL,NULL", "'d',NULL,2", "'e',1,3"} {
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			for _, tc := range csvNullOrderCases {
				f, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "stock", Where: tc.where})
				if err != nil {
					t.Fatal(tc.where, err)
				}
				s := f.databaseSelection(requestMetadata{}, driver, "stock")
				rows, err := db.Query("SELECT t."+quote("id")+" FROM "+data+s.Clause, s.Args...)
				if err != nil {
					t.Fatal(s.Clause, err)
				}
				var ids strings.Builder
				for rows.Next() {
					var id string
					if err := rows.Scan(&id); err != nil {
						rows.Close()
						t.Fatal(err)
					}
					ids.WriteString(id)
				}
				rows.Close()
				if rows.Err() != nil || ids.String() != tc.want {
					t.Errorf("%s: got %q, want %q (%v)", tc.where, ids.String(), tc.want, rows.Err())
				}
			}
		})
	}
}
