package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

type numericFilterCase struct{ where, want string }

// Evaluate the same expressions against typed CSV and each live engine.
func checkNumericFunctions(t *testing.T, cases []numericFilterCase) {
	t.Helper()
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?divisor=2&bad=not-a-number", nil), "/")
	table, err := (models.CSVSourceData{Contents: "id,amount,units\na,5.75,2\nb,-5.75,2\nc,6,0\nd,,3\ne,3.25,\nf,0.3,1", ColumnTypes: models.CSVColumnTypes{"amount": {Type: "DECIMAL"}, "units": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("csv", func(t *testing.T) {
		for _, tc := range cases {
			f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where + " ORDER BY id"})
			if err != nil {
				t.Fatal(tc.where, err)
			}
			var got string
			for _, row := range f.selectRows(table, meta).Rows {
				got += row[0]
			}
			if got != tc.want {
				t.Errorf("%s got %q want %q", tc.where, got, tc.want)
			}
		}
	})
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(name string) string { return dbsource.QuoteIdentifier(driver, name) }
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + quote("id") + ",5.75 AS " + quote("amount") + ",2 AS " + quote("units") + from
			for _, row := range []string{"'b',-5.75,2", "'c',6,0", "'d',NULL,3", "'e',3.25,NULL", "'f',0.3,1"} {
				if driver == "oracle" {
					row = strings.ReplaceAll(row, "NULL", "CAST(NULL AS NUMBER)")
				}
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			for _, tc := range cases {
				checkFilterRows(t, db, driver, data, meta, tc.where+" ORDER BY id", tc.want)
			}
		})
	}
}

func TestNumericRemainder(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"mod(amount,units) = 1.75", "a"}, {"amount % units = -1.75", "b"},
		{"MOD(amount,units) IS NULL", "cde"}, {"NOT (amount % units > 0)", "b"},
		{"amount % 0.1 = 0", "cf"}, {"MOD(amount,0) IS NULL", "abcdef"},
		{"amount % '{{request.query.divisor}}' = 1.25", "e"},
		{"amount % '{{request.query.bad}}' IS NULL", "abcdef"},
		{"1 + amount % 2 * 2 = 4.5", "a"}, {"amount > 5 % 2", "ace"},
		{"MOD(MOD(amount,2),0.5) = 0.25", "ae"},
	})
}

func TestRemainderParametersAndLimits(t *testing.T) {
	for _, q := range []string{"MOD(a) = 1", "MOD(a,) = 1", "MOD(a,b,c) = 1", "MOD(,b) = 1", "MOD(a,2 = 1", "a %% b = 1", "a % = 1", "MOD(1,2)=1", strings.Repeat("MOD(", 66) + "a" + strings.Repeat(",2)", 66) + "=1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database", Where: `MOD("Unit price", '{{request.query.divisor}}') > 0`})
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?divisor=2.125", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		s := f.databaseSelection(meta, driver, "stock")
		if strings.Contains(s.Clause, "2.125") || !strings.Contains(s.Clause, "NULLIF(") || !reflect.DeepEqual(s.Args, []any{"2.125", "0"}) || strings.Contains(s.Clause, " % ") != (driver == "sqlserver") {
			t.Fatal(driver, s)
		}
	}
}
