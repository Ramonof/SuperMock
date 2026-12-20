package rest

import (
	"SuperStub/internal/domain/models"
	"testing"
)

func TestSubstringFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`SUBSTRING(name FROM 2 FOR 1) = '😀'`, "d"},
		{`substring("name" from 2) = {{request.query.q}}`, "a"},
		{`SUBSTRING(LOWER(TRIM(name)) FROM 2 FOR 8) = '{{request.query.suffix}}'`, "ab"},
		{`SUBSTRING(UPPER(name) FROM 1 FOR 2) IN (SUBSTRING(UPPER({{jsonPath request.body '$.item'}}) FROM 1 FOR 2), 'CO')`, "bc"},
		{`SUBSTRING(name FROM -1 FOR 3) = 'C'`, "c"},
		{`SUBSTRING(name FROM 0 FOR 3) LIKE 'Co%'`, "c"},
		{`SUBSTRING(SUBSTRING(name FROM 2) FROM 2 FOR 2) = 'co'`, "c"},
		{`CHAR_LENGTH(SUBSTRING(name FROM 1 FOR 3)) = 2`, "d"},
		{`POSITION('a' IN SUBSTRING(name FROM 2)) = 3`, "a"},
		{`SUBSTRING(name FROM 1) = SUBSTRING({{request.query.missing}} FROM 1)`, ""},
		{`id <> 'd' ORDER BY LOWER(SUBSTRING(TRIM(name) FROM 2 FOR 1)), id DESC`, "bac"},
	})
}

func TestSubstringBoundsAndValidation(t *testing.T) {
	for _, bad := range []string{
		"SUBSTRING(name)='x'", "SUBSTRING(name FROM)='x'", "SUBSTRING(name FROM 1 FOR -1)='x'", "SUBSTRING(name FROM 1.5)='x'",
		"SUBSTRING(name FROM 99999999999999999999)='x'", "SUBSTRING(name FROM 1 FOR 99999999999999999999)='x'", "SUBSTRING(name FROM 1 FOR 2; DELETE)='x'",
		"SUBSTRING(name FROM 2) = SUBSTRING('abc' FROM 3 FOR)", "ORDER BY SUBSTRING(name FROM 2 FOR 3, id)",
	} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	table, err := models.ParseCSVTable("name\n😀猫ab")
	if err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{`SUBSTRING(name FROM 2 FOR 1)='猫'`, `SUBSTRING(name FROM 30)=''`, `SUBSTRING(name FROM 2 FOR 0)=''`, `SUBSTRING(name FROM -4 FOR 2)=''`, `SUBSTRING(name FROM -2) = name`} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil || len(f.selectRows(table, requestMetadata{}).Rows) != 1 {
			t.Error(where, err)
		}
	}
}
