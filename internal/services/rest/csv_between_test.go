package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

var betweenCases = []struct{ where, want string }{
	{"qty BETWEEN SYMMETRIC 3 AND 1", "abc"},
	{"qty BETWEEN SYMMETRIC 1 AND 3", "abc"},
	{"qty NOT BETWEEN SYMMETRIC 3 AND 1", "d"},
	{"qty NOT BETWEEN ASYMMETRIC 3 AND 1", "abcd"},
	{"qty BETWEEN 3 AND 1", ""},
	{"qty BETWEEN ASYMMETRIC 3 AND 1", ""},
	{"qty between symmetric 2 and 2", "b"},
	{"qty BETWEEN SYMMETRIC 3 AND 1 AND id <> 'b' OR id='e'", "ace"},
	{"(qty BETWEEN SYMMETRIC 3 AND 1) IS UNKNOWN", "e"},
	{"qty BETWEEN SYMMETRIC {{request.query.top}} AND {{request.query.bottom}}", "abc"},
	{"qty NOT BETWEEN SYMMETRIC {{request.query.missing}} AND 2", ""},
	{"qty BETWEEN SYMMETRIC qty + 1 AND qty - 1", "abcd"},
	{"qty*2 BETWEEN SYMMETRIC (2+4) AND 2", "abc"},
	{"LOWER(id) BETWEEN SYMMETRIC 'd' AND 'b'", "bcd"},
	{"NOT (id BETWEEN SYMMETRIC 'c' AND 'a')", "de"},
}

func betweenRequest() requestMetadata {
	return newRequestMetadata(httptest.NewRequest("GET", "/?top=3&bottom=1", nil), "/")
}
func TestCSVBetweenSymmetric(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,qty\na,1\nb,2\nc,3\nd,4\ne,\n", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range betweenCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Error(tc.where, err)
			continue
		}
		var ids strings.Builder
		for _, row := range f.selectRows(table, betweenRequest()).Rows {
			ids.WriteString(row[0])
		}
		if ids.String() != tc.want {
			t.Errorf("%s got %q, want %q", tc.where, ids.String(), tc.want)
		}
	}
}
func TestBetweenSymmetricValidation(t *testing.T) {
	for _, s := range []string{
		"qty BETWEEN SYMMETRIC 1", "qty BETWEEN ASYMMETRIC 2 AND", "qty BETWEEN SYMMETRIC 1 AND 2; DELETE FROM data",
		"qty BETWEEN SYMMETRIC ASYMMETRIC 2 AND 3",
		strings.Repeat("qty+", 100) + "qty BETWEEN SYMMETRIC 1 AND 2",
	} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: s}); err == nil {
			t.Errorf("accepted %.80q", s)
		}
	}
	for _, s := range []string{"qty BETWEEN symmetric AND qty", "qty BETWEEN asymmetric AND qty", `qty BETWEEN "symmetric" AND "asymmetric"`} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: s}); err != nil {
			t.Error(s, err)
		}
	}
}
func TestDatabaseBetweenSymmetric(t *testing.T) {
	for _, driver := range []string{"postgresql", "mysql", "oracle", "sqlserver"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + dbsource.QuoteIdentifier(driver, "id") + ",1 AS " + dbsource.QuoteIdentifier(driver, "qty") + from
			for _, row := range []string{"'b',2", "'c',3", "'d',4", "'e',NULL"} {
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			for _, tc := range betweenCases {
				checkFilterRows(t, db, driver, data, betweenRequest(), tc.where+" ORDER BY id", tc.want)
			}
		})
	}
}
