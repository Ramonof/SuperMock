package rest

import (
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestCSVExpressionsOnBothSides(t *testing.T) {
	table, err := (models.CSVSourceData{
		Contents: "id,price,cost,tax,base price,code,ship,arrival\n" +
			"a,0.3,0.1,0.2,1,a,2024-02-28,29/02/2024\n" +
			"b,12,5,2,3,c,2024-03-01,29/02/2024\n" +
			"c,7,7,0,7,c,2024-03-02,02/03/2024\n" +
			"d,1,1,,1,d,2024-03-02,\n" +
			"e,9007199254740993,9007199254740992,1,5,b,2024-03-01,01/03/2024\n",
		ColumnTypes: models.CSVColumnTypes{
			"price": {Type: "DECIMAL"}, "cost": {Type: "DECIMAL"}, "tax": {Type: "DECIMAL"},
			"base price": {Type: "INTEGER"}, "ship": {Type: "DATE"}, "arrival": {Type: "DATE", Format: "dd/MM/yyyy"},
		},
	}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"price = cost + tax":                                           "ace",
		"price > cost + tax":                                           "b",
		"price - tax = cost":                                           "ace",
		"price + tax = 2 * (cost + tax) - cost":                        "ace",
		"price > cost * 2 + tax":                                       "",
		"price = 2 + 5 * 2":                                            "b",
		"price BETWEEN cost AND cost + tax":                            "ace",
		"price NOT BETWEEN cost - 1 AND cost * 2":                      "ab",
		`price BETWEEN "base price" / 2 AND ("base price" + cost) * 2`: "bcde",
		`price = "base price"`:                                         "cd",
		"NOT (price < cost / tax)":                                     "be",
		"NOT (price > missing + 1)":                                    "",
		"NOT (price = code)":                                           "",
		"NOT (price = code + 1)":                                       "",
		"ship < arrival":                                               "a",
		"NOT ship < arrival":                                           "bce",
		"id <> code ORDER BY id DESC":                                  "eb",
		"(id = code AND price = cost) OR price > tax + cost":           "bcd",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil {
			t.Error(where, err)
			continue
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != want {
			t.Errorf("%s: got %q want %q", where, got, want)
		}
	}
}

func TestCSVInvalidComparisonExpressions(t *testing.T) {
	for _, where := range []string{
		"price > ", "price > tax +", "price = cost / ()", "price < (cost + 1", "price > tax -- cost",
		"price BETWEEN cost + 1 AND", "price = tax; SELECT 1", "price = UNKNOWN_FUNCTION(tax)", "price = NULL",
		"price = SELECT", "price > (SELECT cost)", "price > 'prefix{{request.query.min}}' + 1",
		"price = " + strings.Repeat("(", 65) + "cost" + strings.Repeat(")", 65),
		strings.Repeat("price+", 160) + "price > " + strings.Repeat("cost+", 160) + "tax",
	} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where}); err == nil {
			t.Errorf("accepted %.80q", where)
		}
	}
}

func TestDatabaseComparisonExpressions(t *testing.T) {
	filter, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database",
		Where: `price BETWEEN cost - 0.5 AND cost + tax * 2 AND price / 2 >= cost / qty AND code <> other`})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ driver, column, placeholder string }{
		{"postgresql", `t."cost"`, "$1"}, {"mysql", "t.`cost`", "?"},
		{"oracle", `t."cost"`, ":1"}, {"sqlserver", "t.[cost]", "@p1"},
	} {
		t.Run(tc.driver, func(t *testing.T) {
			s := filter.databaseSelection(requestMetadata{}, tc.driver, "stock")
			if !reflect.DeepEqual(s.Args, []any{"0.5", "2", "2"}) ||
				!strings.Contains(s.Clause, ">= ("+tc.column+" - CAST("+tc.placeholder+" AS DECIMAL(2,1))") ||
				!strings.Contains(s.Clause, ">= ("+tc.column+" * 1.0 / NULLIF(") {
				t.Fatal(s)
			}
			db := testFilterDB(t, tc.driver)
			from := ""
			if tc.driver == "oracle" {
				from = " FROM dual"
			}
			var cols []string
			for i, name := range []string{"price", "cost", "tax", "qty", "code", "other"} {
				value := []string{"12", "10", "1", "2", "'a'", "'b'"}[i]
				cols = append(cols, value+" AS "+dbsource.QuoteIdentifier(tc.driver, name))
			}
			data := "(SELECT " + strings.Join(cols, ",") + from
			for _, row := range []string{"12,10,1,0,'a','b'", "13,10,1,2,'a','b'", "12,10,1,2,'c','c'", "12,10,NULL,2,'a','b'"} {
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			var count int
			if err := db.QueryRow("SELECT COUNT(*) FROM "+data+s.Clause, s.Args...).Scan(&count); err != nil || count != 1 {
				t.Fatal(count, err)
			}
		})
	}
}
