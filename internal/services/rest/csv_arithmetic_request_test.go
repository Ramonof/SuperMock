package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestRequestNumbersInCSVArithmetic(t *testing.T) {
	const where = `price * '{{request.query.qty}}' BETWEEN '{{request.headers.Min}}' + discount AND '{{jsonPath request.body "$.budget"}}' - discount`
	binding := &models.CSVBinding{Name: "stock", Where: where}
	stub := models.RestStub{ID: 1, Name: "lookup", Method: "POST", Path: "/stock", Type: "template",
		ResponseBody:      `{{data.items.0.product}}/{{jsonPath request.body '$.budget'}}`,
		RequestConditions: &models.RequestConditions{DataSource: binding}}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "product,price,discount\ntea,0.1,0.05\nmilk,1,0.1\n",
		types: models.CSVColumnTypes{"price": {Type: "DECIMAL"}, "discount": {Type: "DECIMAL"}}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ qty, min, body, want string }{
		{"3", "0.25", `{"budget":0.35}`, "tea/0.35"},
		{"2e0", "1", `{"budget":2.1}`, "milk/2.1"},
		{"3", "0.25", `{"budget":0.34999999999999999}`, ""},
		{"3", "0.25", `{"budget":null}`, ""},
		{"3", "0.25", `{"budget":[10]}`, ""},
		{"3", "0.25", `{"budget":"2 + 1"}`, ""},
		{"", "0.25", `{"budget":10}`, ""},
		{"3", "", `{"budget":10}`, ""},
		{"1e99999", "0", `{"budget":10}`, ""},
	} {
		req := httptest.NewRequest("POST", "/projects/1/stock?qty="+tc.qty, strings.NewReader(tc.body))
		if tc.min != "" {
			req.Header.Set("Min", tc.min)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if tc.want == "" && w.Code != 404 || tc.want != "" && (w.Code != 200 || w.Body.String() != tc.want) {
			t.Errorf("%+v: got %d %q", tc, w.Code, w.Body.String())
		}
	}
}

func TestDatabaseRequestArithmetic(t *testing.T) {
	filter, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database",
		Where: `NOT (price * '{{request.query.qty}}' > '{{request.headers.Max}}' + discount)`})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "oracle", "sqlserver"} {
		t.Run(driver, func(t *testing.T) {
			selection := func(max string) dbsource.Selection {
				req := httptest.NewRequest("GET", "/?qty=2e0", nil)
				req.Header.Set("Max", max)
				return filter.databaseSelection(newRequestMetadata(req, "/"), driver, "stock")
			}
			valid := selection("5.75")
			if !reflect.DeepEqual(valid.Args, []any{"2", "5.75"}) || strings.Contains(valid.Clause, "5.75") {
				t.Fatal(valid)
			}
			for _, invalid := range []string{"", "0/1", "2 + 3", "0 OR 1=1", "1e999999", "NaN"} {
				s := selection(invalid)
				if !reflect.DeepEqual(s.Args, []any{"2", nil}) || invalid != "" && strings.Contains(s.Clause, invalid) {
					t.Fatal(invalid, s)
				}
			}
			t.Run("live", func(t *testing.T) {
				db := testFilterDB(t, driver)
				query := "SELECT COUNT(*) FROM (SELECT 3 AS " + dbsource.QuoteIdentifier(driver, "price") +
					", 0.25 AS " + dbsource.QuoteIdentifier(driver, "discount")
				if driver == "oracle" {
					query += " FROM dual"
				}
				query += ") t"
				for value, want := range map[string]int{"5.75": 1, "5.749": 0, "bad": 0, "": 0} {
					s := selection(value)
					var count int
					if err := db.QueryRow(query+s.Clause, s.Args...).Scan(&count); err != nil || count != want {
						t.Fatal(value, count, s, err)
					}
				}
			})
		})
	}
}

func TestCSVArithmeticMissingNumbersStayUnknown(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "x\n3\n", ColumnTypes: models.CSVColumnTypes{"x": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{
		`NOT (x > '{{request.query.limit}}' + 1)`,
		`NOT ('{{jsonPath request.body "$.x"}}' * x > 1)`,
		`NOT (x / '{{request.headers.Divisor}}' > 1)`,
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil || len(f.selectRows(table, newRequestMetadata(httptest.NewRequest("GET", "/", nil), "/")).Rows) != 0 {
			t.Fatal(where, err)
		}
	}
}

func TestRequestDecimalLimitsDoNotRound(t *testing.T) {
	for _, tc := range []struct {
		driver, input, want string
		precision, scale    int
	}{
		{"mysql", "-.25", "-0.25", 2, 2},
		{"postgresql", "-0.00", "0", 1, 0},
		{"oracle", "+001.250E+2", "125", 3, 0},
		{"sqlserver", "9007199254740993.050", "9007199254740993.05", 18, 2},
		{"mysql", "1e-31", "", 1, 0},
		{"sqlserver", "1e38", "", 1, 0},
		{"oracle", "1e-39", "", 1, 0},
		{"postgresql", "1e99999", "", 1, 0},
	} {
		p, precision, scale := requestDecimal(tc.input, tc.driver)
		if (p.op == "NULL") != (tc.want == "") || p.operand != tc.want || precision != tc.precision || scale != tc.scale {
			t.Errorf("%v: got %q %s (%d,%d)", tc, p.operand, p.op, precision, scale)
		}
	}
}
