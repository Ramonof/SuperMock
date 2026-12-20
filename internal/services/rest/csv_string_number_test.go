package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

type stringNumberCase struct{ where, ids string }

func (tc stringNumberCase) query() string {
	if strings.Contains(tc.where, "ORDER BY ") {
		return tc.where
	}
	return tc.where + " ORDER BY id"
}

func checkStringNumbers(t *testing.T, cases []stringNumberCase) {
	t.Helper()
	req := httptest.NewRequest("POST", "/?q=Tea&suffix=ea&target=2.5", strings.NewReader(`{"item":"Tea"}`))
	meta := newRequestMetadata(req, "/")
	table, err := (models.CSVSourceData{Contents: "id,name,qty\na, Tea,1\nb,TEA ,2\nc,Cocoa,3\nd,猫😀,4", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("csv", func(t *testing.T) {
		for _, tc := range cases {
			f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: tc.query()})
			if err != nil {
				t.Fatalf("%s: %v", tc.where, err)
			}
			if err = f.prepareRequest(&meta, req); err != nil {
				t.Fatal(err)
			}
			var got string
			for _, row := range f.selectRows(table, meta).Rows {
				got += row[0]
			}
			if got != tc.ids {
				t.Errorf("%s got %q want %q", tc.where, got, tc.ids)
			}
		}
	})
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			q := func(name string) string { return dbsource.QuoteIdentifier(driver, name) }
			from, prefix := "", ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			if driver == "sqlserver" {
				prefix = "N"
			}
			data := "(SELECT 'a' AS " + q("id") + "," + prefix + "' Tea' AS " + q("name") + ",1 AS " + q("qty") + from
			for i, s := range []string{"TEA ", "Cocoa", "猫😀"} {
				data += " UNION ALL SELECT '" + string(rune('b'+i)) + "'," + prefix + "'" + s + "'," + string(rune('2'+i)) + from
			}
			data += ") t"
			for _, tc := range cases {
				f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: tc.query()})
				if err != nil {
					t.Fatal(err)
				}
				if err = f.prepareRequest(&meta, req); err != nil {
					t.Fatal(err)
				}
				checkFilterRows(t, db, driver, data, meta, tc.query(), tc.ids)
			}
		})
	}
}

func TestStringLengthFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`CHAR_LENGTH(name) = 4`, "ab"},
		{`character_length(TRIM("name")) BETWEEN 3 AND 4`, "ab"},
		{`CHAR_LENGTH(name) = 2`, "d"},
		{`OCTET_LENGTH(name) > CHAR_LENGTH(name) AND id='d'`, "d"},
		{`qty + CHAR_LENGTH(name) = 6`, "bd"},
		{`ABS(CHAR_LENGTH(name)-5) = 0`, "c"},
		{`CHAR_LENGTH(TRIM(name)) = CHAR_LENGTH('T{{request.query.suffix}}')`, "ab"},
		{`CHAR_LENGTH(name) > CHAR_LENGTH({{jsonPath request.body '$.item'}})`, "abc"},
		{`CHAR_LENGTH(name) + CHAR_LENGTH({{request.query.missing}}) IS NULL`, "abcd"},
		{`COALESCE(CHAR_LENGTH(NULL),CHAR_LENGTH(name)) = 4`, "ab"},
	})
}

func TestStringLengthValidation(t *testing.T) {
	for _, bad := range []string{"CHAR_LENGTH() = 1", "CHAR_LENGTH(name,qty) = 2", "CHAR_LENGTH(7) = 1", "CHAR_LENGTH(name + 1)=2", "CHAR_LENGTH(name) LIKE '2'", "OCTET_LENGTH(UPPER(name)=5", "CHAR_LENGTH(name) = CHAR_LENGTH(12)", "CHAR_LENGTH(name) = 1; DELETE FROM t"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	table, err := (models.CSVSourceData{Contents: "name,qty\n,1\nx,2", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]int{"CHAR_LENGTH(name) = 0": 1, "NOT CHAR_LENGTH(qty)=0": 0, "COALESCE(CHAR_LENGTH(missing),0)=0": 0, "CHAR_LENGTH(missing) IS NULL": 0} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil || len(f.selectRows(table, requestMetadata{}).Rows) != want {
			t.Error(where, err)
		}
	}
}

func TestBitLengthFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`bit_length(name) = 8 * OCTET_LENGTH(name)`, "abcd"},
		{`BIT_LENGTH(TRIM(name)) > BIT_LENGTH({{request.query.suffix}})`, "abcd"},
		// "猫😀" occupies 48 bits as nvarchar and 56 bits in UTF-8.
		{`BIT_LENGTH(name) IN (48, 56)`, "d"},
		{`BIT_LENGTH(name) > BIT_LENGTH(id) AND id = 'd'`, "d"},
		{`BIT_LENGTH(name) + BIT_LENGTH({{request.query.missing}}) IS NULL`, "abcd"},
		{`COALESCE(BIT_LENGTH(NULL), BIT_LENGTH(name)) > 0`, "abcd"},
		{`id <> 'd' ORDER BY BIT_LENGTH(name) DESC, id`, "cab"},
	})
	for _, bad := range []string{"BIT_LENGTH()=0", "BIT_LENGTH(name, id)=0", "BIT_LENGTH(3)=0", "BIT_LENGTH(name))=7", "BIT_LENGTH(name)=8; SELECT 1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "data", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestBitLengthUTF8(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,name\na,猫😀\nb,\nc,é"}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, id := range map[string]string{"BIT_LENGTH(name)=56": "a", "BIT_LENGTH(name)=0": "b", "BIT_LENGTH(name)=16": "c"} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "data", Where: where})
		if err != nil {
			t.Fatal(err)
		}
		if rows := f.selectRows(table, requestMetadata{}).Rows; len(rows) != 1 || rows[0][0] != id {
			t.Error(where, rows)
		}
	}
}
