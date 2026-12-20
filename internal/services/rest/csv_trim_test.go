package rest

import (
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestTrimDirections(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`CHAR_LENGTH(TRIM(LEADING FROM name)) = 3`, "a"},
		{`CHAR_LENGTH(TRIM(trailing FROM "name")) = 3`, "b"},
		{`LOWER(TRIM(BOTH ' ' FROM name)) = LOWER({{request.query.q}})`, "ab"},
		{`TRIM(LEADING 'C' FROM name) = 'ocoa'`, "c"},
		{`TRIM(TRAILING 'a' FROM name) = 'Coco'`, "c"},
		{`TRIM('猫' FROM name) = '😀'`, "d"},
		{`TRIM(BOTH 'o' FROM SUBSTRING(name FROM 2 FOR 3)) = 'c'`, "c"},
		{`TRIM(name) IN (TRIM(LEADING '-' FROM '--Tea'),TRIM(TRAILING '+' FROM 'TEA++'))`, "ab"},
		{`LOWER(TRIM(name)) = LOWER(TRIM('''' FROM '''Tea'''))`, "ab"},
		{`TRIM(LEADING 'T' FROM TRIM(name)) = TRIM('T' FROM {{request.query.q}}) AND id='a'`, "a"},
		{`CHAR_LENGTH(TRIM('a' FROM name)) = 3 AND id='a'`, "a"},
		{`TRIM(TRAILING 'x' FROM name) = TRIM(LEADING 'a' FROM {{request.query.missing}})`, ""},
		{`id <> 'd' ORDER BY CHAR_LENGTH(TRIM(LEADING 'T' FROM TRIM(name))) NULLS LAST, id DESC`, "bac"},
		{`id <> 'd' ORDER BY LOWER(TRIM(LEADING 'C' FROM TRIM(name))) NULLS FIRST, id`, "cab"},
	})
}

func TestTrimCharacterBinding(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "stock", Where: `TRIM('''' FROM name) = TRIM(LEADING ';' FROM ';Tea') ORDER BY TRIM(TRAILING '猫' FROM name) NULLS FIRST`})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "oracle", "sqlserver"} {
		s := f.databaseSelection(requestMetadata{}, driver, "stock")
		want := []any{"'", ";", ";Tea", "猫"}
		if driver == "mysql" || driver == "sqlserver" {
			want = append(want, "猫")
		}
		if !reflect.DeepEqual(s.Args, want) || strings.ContainsAny(s.Clause, "';猫") {
			t.Errorf("%s: %+v", driver, s)
		}
	}
}

func TestTrimCharacterValidation(t *testing.T) {
	for _, bad := range []string{
		`TRIM('xx' FROM name)='x'`, `TRIM('' FROM name)='x'`, `TRIM(LEADING name)='x'`,
		`TRIM(LEADING 'x' FROM name; DELETE)='x'`, `TRIM(BOTH '{{request.query.q}}' FROM name)='x'`,
		`TRIM(TRAILING 'x' FROM )='x'`, `ORDER BY TRIM(TRAILING '  ' FROM name)`,
		`CHAR_LENGTH(TRIM(BOTH 'xx' FROM name)) = 1`, "TRIM('\x00' FROM name) = 'x'",
	} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	table, err := models.ParseCSVTable("name,leading,both\n😀😀a😀, xyz,xy ")
	if err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{
		`TRIM('😀' FROM name)='a'`, `TRIM(LEADING '😀' FROM name)='a😀'`,
		`TRIM(TRAILING '😀' FROM name)='😀😀a'`, `TRIM(leading)='xyz' AND TRIM(both)='xy'`,
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil || len(f.selectRows(table, requestMetadata{}).Rows) != 1 {
			t.Error(where, err)
		}
	}
}
