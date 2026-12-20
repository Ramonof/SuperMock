package rest

import (
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestComputedInFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`CHAR_LENGTH(name) IN (2,4)`, "abd"},
		{`qty * 2 NOT IN (2, 6)`, "bd"},
		{`POSITION('a' IN LOWER(name)) IN (qty + 1, 5)`, "bc"},
		{`qty + 1 IN (CHAR_LENGTH(name),2)`, "a"},
		{`qty IN (CHAR_LENGTH(name)-3,{{request.query.target}} * 0 + 4)`, "ad"},
		{`MOD(qty,2) IN (NULL, 0)`, "bd"},
		{`MOD(qty,2) NOT IN (NULL, 0)`, ""},
		{`qty + 0 NOT IN (1,{{request.query.missing}})`, ""},
		{`qty IN (NULLIF(qty,2),1)`, "acd"},
		{`qty IN (CHAR_LENGTH({{jsonPath request.body '$.item'}}), qty-1)`, "c"},
		{`LOWER(TRIM(name)) IN (LOWER(name), 'tea')`, "abcd"},
		{`name NOT IN (name, NULL)`, ""},
		{`qty IN (qty, 7)`, "abcd"},
	})
}

func TestComputedInCSV(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,price,other\na,0.10,0.3\nb,2.5,\nc,,1\nd,4.0,5", ColumnTypes: models.CSVColumnTypes{"price": {Type: "DECIMAL"}, "other": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"price * 3 IN (other,7.5)":       "ab",
		"price * 3 NOT IN (other,1)":     "d",
		"price IN (other,2.5)":           "b",
		"price NOT IN (other,1)":         "ad",
		"price / 0 NOT IN (1,2)":         "",
		"price / 0 IN (NULL)":            "",
		"price + 1 IN (3.5,other)":       "bd",
		"price NOT IN (unknown + 1, 99)": "",
		"id IN (upper(id), 'a')":         "a",
		"id NOT IN (other)":              "",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil {
			t.Fatal(where, err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != want {
			t.Errorf("%s got %s want %s", where, got, want)
		}
	}
	for _, bad := range []string{"qty*2 IN ()", "LOWER(name) IN (qty+1)", "qty+1 IN (LOWER(name))", "id IN (SELECT qty FROM stock)", "qty IN (1,other+)", "qty*2 IN (" + strings.Repeat("qty+1,", 130) + "1)"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
