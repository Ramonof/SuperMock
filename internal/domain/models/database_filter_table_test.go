package models

import "testing"

func TestDatabaseLocalFilterPreservesPrecisionAndNulls(t *testing.T) {
	var table CSVTable
	for _, raw := range []string{`{"flag":true,"n":9007199254740993.05,"note":""}`, `{"flag":null,"n":null,"note":null}`} {
		if err := table.AppendJSONRow([]byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	filtered, err := table.ForLocalFilter()
	if err != nil {
		t.Fatal(err)
	}
	for col, raw := range []string{"TRUE", "9007199254740993.04", ""} {
		value, err := filtered.Operand(col, raw)
		cell := filtered.Cell(col, filtered.Rows[0][col])
		expected := 0
		if col == 1 {
			expected = 1
		}
		if err != nil || cell.Null() || cell.Compare(value) != expected || !filtered.Cell(col, filtered.Rows[1][col]).Null() {
			t.Fatal(col, cell, value, err)
		}
	}
	if table.typed != nil {
		t.Fatal("mutated original table")
	}
	if err := table.AppendJSONRow([]byte(`{"flag":false,"n":"2","note":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := table.ForLocalFilter(); err == nil {
		t.Fatal("accepted inconsistent numeric column")
	}
}
