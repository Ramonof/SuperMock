package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestCSVArithmeticExactNumbersAndNulls(t *testing.T) {
	table, err := (models.CSVSourceData{
		Contents:    "id,price,tax,units sold,raw\na,0.1,0.2,4,3\nb,9007199254740993.10,0.30,2,1\nc,1,,5,3\nd,,0.2,1,2\ne,-1.25,0.25,6,7",
		ColumnTypes: models.CSVColumnTypes{"price": {Type: "DECIMAL"}, "tax": {Type: "DECIMAL"}, "units sold": {Type: "INTEGER"}},
	}).Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?max=3e-1&bad=0x15&huge=1e99999999", nil), "/")
	for _, tc := range []struct{ where, want string }{
		{"price + tax = 0.3", "a"},
		{"price + tax + 1 = 2", ""},
		{"price - (tax) > 0", "b"},
		{"price + tax * 2 = 0.5", "a"},
		{"(price + tax) * 2 = 0.6", "a"},
		{"2 * (price + tax) BETWEEN -2 AND 1", "ae"},
		{"(price + tax) / (2 - 2) <> 1", ""},
		{"NOT (1 / (price - price) = 2)", ""},
		{"(price = 1 OR (price + tax) / 2 * 4 = 0.6) AND (id) <> 'b'", "ac"},
		{"price - tax - 1 = -1.1", "a"},
		{"(2 * price) / (4 * tax) = 0.25", "a"},
		{"(price + tax) * 1 NOT BETWEEN -1 AND '{{request.query.max}}'", "b"},
		{"price-tax == 9007199254740992.80", "b"},
		{"price + tax BETWEEN -1 AND '{{request.query.max}}' ORDER BY price", "ea"},
		{"price + tax NOT BETWEEN -1 AND 0.3", "b"},
		{"NOT (price - tax < 0)", "b"},
		{`"units sold" - 0.5 = 3.5`, "a"},
		{`price + "units sold" >= 4.75`, "bce"},
		{"NOT (price + raw > 0)", ""},
		{"NOT (price + missing > 0)", ""},
		{"NOT (price + tax > '{{request.query.absent}}')", ""},
		{"NOT (price + tax < '{{request.query.bad}}')", ""},
		{"NOT (price + tax < '{{request.query.huge}}')", ""},
		{"price + 0.20 = 0.30 OR price - 1.25 <= -2.5", "ae"},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		got := ""
		for _, row := range f.selectRows(table, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.where, got, tc.want)
		}
	}
	for _, where := range []string{"price + = 2", "price + 'tax' > 1", "price -- tax = 4", "price + 1234567890123456789 = 1", "price + 1; = 2", "price / () > 1", "price * (tax + 1 > 0", "1 = 1", "price /* tax */ = 1", "price - -(tax) = 1", strings.Repeat("price+", 256) + "1 > 2", strings.Repeat("(", 66) + "price" + strings.Repeat(")", 66) + " = 1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where}); err == nil {
			t.Errorf("accepted %s", where)
		}
	}
}

func TestDatabaseArithmeticUsesQuotedColumnsAndBoundDecimals(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database", Where: `price - "Tax amount" > '{{request.query.cutoff}}' AND qty + 0.125 BETWEEN 1 AND 2`})
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?cutoff=2.75", nil), "/")
	for _, tc := range []struct{ driver, expr, placeholder string }{
		{"postgresql", `(t."price" - t."Tax amount") > $1`, "$2"},
		{"oracle", `(t."price" - t."Tax amount") > :1`, ":2"},
		{"mysql", "(t.`price` - t.`Tax amount`) > ?", "?"},
		{"sqlserver", "(t.[price] - t.[Tax amount]) > @p1", "@p2"},
	} {
		selection := f.databaseSelection(meta, tc.driver, "stock")
		if !strings.Contains(selection.Clause, tc.expr) || !strings.Contains(selection.Clause, "CAST("+tc.placeholder+" AS DECIMAL(4,3))") || !reflect.DeepEqual(selection.Args, []any{"2.75", "0.125", "1", "0.125", "2"}) {
			t.Fatal(tc, selection)
		}
		missing := f.databaseSelection(requestMetadata{}, tc.driver, "stock")
		if missing.Args[0] != nil {
			t.Fatal(missing)
		}
	}
}

func TestCSVProductsAndQuotients(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,a,b\nx,0.1,3\ny,1,0\nz,,5\nw,6,\nu,-3,2\nv,9007199254740993,2\n",
		ColumnTypes: models.CSVColumnTypes{"a": {Type: "DECIMAL"}, "b": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"a * b = 0.3": "x", "a / b BETWEEN -2 AND -1": "u", "a / b > 0": "xv",
		"NOT a / b > 0": "u", "NOT (b / 0 = 1)": "", "a * 2 = 18014398509481986": "v",
		"b / 2 = 1.5": "x", "a / 0.2 = 0.5": "x",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "data", Where: where})
		if err != nil {
			t.Fatal(where, err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != want {
			t.Error(where, got, want)
		}
	}
}

func TestExternalProductsAndQuotients(t *testing.T) {
	filter, err := parseCSVFilter(&models.CSVBinding{Name: "q", Kind: "database", Where: "NOT (a / b < 1.5) AND a * 0.1 = 0.3"})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		sel := filter.databaseSelection(requestMetadata{}, driver, "stock")
		if !strings.Contains(sel.Clause, " / NULLIF(") || !reflect.DeepEqual(sel.Args, []any{"1.5", "0.1", "0.3"}) {
			t.Fatal(driver, sel)
		}
		if driver != "postgresql" && driver != "mysql" {
			continue
		}
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			var count int
			err := db.QueryRow("SELECT COUNT(*) FROM (SELECT 3 AS a,2 AS b UNION ALL SELECT 3,0 UNION ALL SELECT 3,NULL UNION ALL SELECT 3,4) AS t"+sel.Clause, sel.Args...).Scan(&count)
			if err != nil || count != 1 {
				t.Fatal(count, err)
			}
		})
	}
}

func TestExternalArithmeticGroupsAndPrecedence(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database",
		Where: "2 * (a + b) / (b - 1) = 10 AND a + b * 2 = 7"})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			sel := f.databaseSelection(requestMetadata{}, driver, "stock")
			if !reflect.DeepEqual(sel.Args, []any{"2", "1", "10", "2", "7"}) {
				t.Fatal(sel)
			}
			db := testFilterDB(t, driver)
			var a int
			err := db.QueryRow("SELECT a FROM (SELECT 3 AS a,2 AS b UNION ALL SELECT 5,1 UNION ALL SELECT 1,3 UNION ALL SELECT 7,NULL) AS t"+sel.Clause, sel.Args...).Scan(&a)
			if err != nil || a != 3 {
				t.Fatal(a, err)
			}
		})
	}
}
