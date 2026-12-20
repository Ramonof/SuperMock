package models

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseCSVPreservesCellsAndNormalizesHeader(t *testing.T) {
	table, err := ParseCSVTable("\uFEFF ID ,Product Name\r\n001,\"Tea, green\"\r\n002,\"two\r\nlines\"\"!\"")
	if err != nil || !reflect.DeepEqual(table.Columns, []string{"id", "product name"}) || !reflect.DeepEqual(table.Rows, [][]string{{"001", "Tea, green"}, {"002", "two\nlines\"!"}}) {
		t.Fatal(table, err)
	}
	empty, err := ParseCSVTable("id,name\n")
	if err != nil || len(empty.Rows) != 0 {
		t.Fatal(empty, err)
	}
}

func TestParseCSVRejectsInvalidTables(t *testing.T) {
	for _, data := range []string{"", "a,A", "a, ", "a,b\n1", "a\n\"oops", "x\n\xff", "x\n\x00", strings.Repeat("x", MaxCSVBytes+1), "x\n" + strings.Repeat("1\n", 10001)} {
		if _, err := ParseCSVTable(data); err == nil {
			t.Fatal("accepted invalid CSV")
		}
	}
}

func TestCSVHeaderViews(t *testing.T) {
	server, err := ParseCSVTable("\uFEFF Code ,SKU,Last Name\na,b,c")
	if err != nil {
		t.Fatal(err)
	}
	runner := server.WithSourceHeaders()
	if runner.Columns[1] != "SKU" || server.Columns[1] != "sku" {
		t.Fatal(server.Columns, runner.Columns)
	}
	for _, tc := range []struct {
		key            string
		exact          bool
		server, runner int
	}{
		{"code", false, 0, 0}, {" Code ", true, 0, 0}, {"SKU", true, 1, 1}, {"sku", true, 1, -1}, {"sku", false, 1, 1}, {"Sku", true, -1, -1}, {"Last Name", true, 2, 2}, {"Unknown", true, -1, -1},
	} {
		if server.ColumnIndex(tc.key, tc.exact) != tc.server || runner.ColumnIndex(tc.key, tc.exact) != tc.runner {
			t.Error(tc)
		}
	}
}
