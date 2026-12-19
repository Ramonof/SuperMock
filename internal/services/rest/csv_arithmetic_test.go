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
	for _, where := range []string{"price + = 2", "price + 'tax' > 1", "price + tax + 1 = 2", "price -- tax = 4", "price + 1234567890123456789 = 1", "price + 1; = 2", "price - (tax) > 0"} {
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
		selection := f.databaseSelection(meta, tc.driver)
		if !strings.Contains(selection.Clause, tc.expr) || !strings.Contains(selection.Clause, "CAST("+tc.placeholder+" AS DECIMAL(4,3))") || !reflect.DeepEqual(selection.Args, []any{"2.75", "0.125", "1", "0.125", "2"}) {
			t.Fatal(tc, selection)
		}
		missing := f.databaseSelection(requestMetadata{}, tc.driver)
		if missing.Args[0] != nil {
			t.Fatal(missing)
		}
	}
}
