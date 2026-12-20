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

func TestNumericCoalesce(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"COALESCE(amount,0) = 0", "d"},
		{"COALESCE(units,0) = 0", "ce"},
		{"COALESCE(amount,units,0) = 3", "d"},
		{"Coalesce(amount % units,units,amount) = 3.25", "e"},
		{"COALESCE(amount, '{{request.query.divisor}}') = 2", "d"},
		{"COALESCE('{{request.query.missing}}',amount,units) = 3", "d"},
		{"amount > COALESCE(units,0) + 1", "ace"},
		{"COALESCE(amount,units) IS NULL", ""},
		{"COALESCE(amount,units) BETWEEN 3 AND 4", "de"},
		{"COALESCE(amount % units, amount % units) IS NULL", "cde"},
	})
}

func TestNumericCoalesceGuardrails(t *testing.T) {
	for _, q := range []string{"COALESCE()=1", "COALESCE(price)=1", "COALESCE(price,)=1", "COALESCE(price,,qty)=1", "COALESCE(price,qty 0)=1", "COALESCE(price,'abc')=1", "COALESCE(1,2)=1", "COALESCE(price,1) = 2; SELECT 3"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
	table, err := models.ParseCSVTable("text\n12")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"COALESCE(typo,0) = 0", "COALESCE(text,0) = 0", "NOT (COALESCE(text,0) > 0)", "COALESCE(typo,0) IS NOT NULL"} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q})
		if err != nil {
			t.Fatal(err)
		}
		if len(f.selectRows(table, requestMetadata{}).Rows) != 0 {
			t.Errorf("matched invalid column %s", q)
		}
	}
}

func TestNumericCoalesceJSONFallback(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `COALESCE('{{jsonPath request.body "$.qty"}}', units, 0) = 2`})
	if err != nil {
		t.Fatal(err)
	}
	table, err := (models.CSVSourceData{Contents: "units\n1\n2\n", ColumnTypes: models.CSVColumnTypes{"units": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for raw, count := range map[string]int{`{"qty":2}`: 2, `{"qty":0}`: 0, `{}`: 1, `{"qty":null}`: 1} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(raw))
		meta := newRequestMetadata(req, "/")
		if err := f.prepareRequest(&meta, req); err != nil {
			t.Fatal(err)
		}
		if got := len(f.selectRows(table, meta).Rows); got != count {
			t.Errorf("%s got %d", raw, got)
		}
	}
}

func TestNumericNullIf(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"NULLIF(units,0) IS NULL", "ce"},
		{"NULLIF(amount,5.750) IS NULL", "ad"},
		{"NULLIF(amount,amount) IS NULL", "abcdef"},
		{"NULLIF(amount,units) IS NOT NULL", "abcef"},
		{"NULLIF(units, '{{request.query.divisor}}') IS NULL", "abe"},
		{"amount / NULLIF(units,0) > 0", "af"},
		{"NULLIF(amount, NULL) = 6", "c"},
		{"NULLIF(NULL,amount) IS NULL", "abcdef"},
		{"COALESCE(NULL, NULLIF(units,2), 0) = 0", "abce"},
		{"amount > NULLIF(units,0)", "a"},
		{"MOD(amount,NULL) IS NULL", "abcdef"},
		{"NOT (NULLIF(amount,5.75) < 0)", "cef"},
	})
	for _, q := range []string{"NULLIF()=1", "NULLIF(amount)=1", "NULLIF(amount,units,1)=1", "NULLIF(amount,NULLx = 1", "NULLIF(NULL,NULL)=1", "amount = NULL", "COALESCE(amount," + strings.Repeat("NULL,", 257) + "0)=1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %.80s", q)
		}
	}
}

func TestNumericAbsoluteValue(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"abs(amount) = 5.75", "ab"},
		{"ABS(amount - units) BETWEEN 3 AND 4", "a"},
		{"ABS(amount) IS NULL", "d"},
		{"amount < Abs(units - '{{request.query.divisor}}')", "bf"},
		{"ABS(MOD(amount, units)) = 1.75", "ab"},
		{"COALESCE(ABS(amount), 0) = 0", "d"},
		{"ABS(amount / units) IS NULL", "cde"},
		{"amount > ABS(NULL)", ""},
	})
}

func TestNumericAbsoluteValueArguments(t *testing.T) {
	for _, bad := range []string{"ABS()=0", "ABS(amount,units)>0", "ABS('text')=amount", "ABS(1)=1", "ABS(amount;)=0"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	table, err := (models.CSVSourceData{Contents: "amount\n-9007199254740993.125\n-9007199254740993.126", ColumnTypes: models.CSVColumnTypes{"amount": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "ABS(amount)=9007199254740993.125"})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.selectRows(table, requestMetadata{}).Rows; len(got) != 1 || got[0][0] != "-9007199254740993.125" {
		t.Fatal(got)
	}
}

func TestNumericIntegerBounds(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"FLOOR(amount) = -6", "b"},
		{"CEILING(amount) = -5", "b"},
		{"ceil(amount) = 6", "ac"},
		{"FLOOR(amount) = CEIL(amount)", "c"},
		{"FLOOR(amount / units) = -3", "b"},
		{"CEILING(amount / units) IS NULL", "cde"},
		{"amount BETWEEN floor(amount) AND CEIL(amount)", "abcef"},
		{"ABS(FLOOR(amount)) = 6", "bc"},
		{"amount > CEIL(units / '{{request.query.divisor}}')", "ac"},
		{"FLOOR(ABS(amount)) = 0", "f"},
	})
}

func TestNumericIntegerBoundPrecision(t *testing.T) {
	for _, bad := range []string{"FLOOR()=0", "CEIL(amount,units)>0", "CEILING(amount,)=0", "CEIL(0)=0", "CEIL(SELECT amount)=0"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	table, err := (models.CSVSourceData{Contents: "amount\n-1.000000000000000001\n1.000000000000000001\n1\n-1", ColumnTypes: models.CSVColumnTypes{"amount": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string]string{"FLOOR(amount)=-2": "-1.000000000000000001", "CEIL(amount)=2": "1.000000000000000001"} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.selectRows(table, requestMetadata{}).Rows; len(got) != 1 || got[0][0] != want {
			t.Fatal(q, got)
		}
	}
}

func TestNumericUnarySigns(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{"-amount > 5", "b"},
		{"+amount = -5.75", "b"},
		{"-(amount + units) < -4", "ac"},
		{"amount - -(units) > 4", "ac"},
		{"amount / -units > 0", "b"},
		{"-2 * units + amount > 1", "ac"},
		{"amount BETWEEN -units AND +units", "f"},
		{"amount < -'{{request.query.divisor}}'", "b"},
		{"-amount IS NULL", "d"},
		{"ABS(-amount) = 5.75", "ab"},
		{"amount * -0.1 = 0.575", "b"},
		{"-(-amount) = amount", "abcef"},
		{"amount > -ABS(units) * 2", "acf"},
		{"amount > -2 * units", "acf"},
	})
}

func TestNumericUnarySignsRejectMalformedOperands(t *testing.T) {
	for _, q := range []string{"amount--units > 0", "--amount=1", "amount > --units", "amount * - = 1", "++amount > 1", "amount = -+units", "-()=1", "amount > -SELECT", "-1 < 1", strings.Repeat("-(", 70) + "amount" + strings.Repeat(")", 70) + "=1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
}
