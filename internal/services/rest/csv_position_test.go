package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestStringPositionFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`POSITION('Tea' IN name) = 2`, "a"},
		{`POSITION(LOWER({{request.query.q}}) IN LOWER(TRIM(name))) = 1`, "ab"},
		{`position('o' in "name") = 2`, "c"},
		{`POSITION('😀' IN name) = 2`, "d"},
		{`POSITION('z' IN name) = 0`, "abcd"},
		{`POSITION(TRIM(name) IN name) > 1`, "a"},
		{`qty = POSITION({{request.query.suffix}} IN {{request.query.q}})`, "b"},
		{`CHAR_LENGTH(name) - POSITION(UPPER({{jsonPath request.body '$.item'}}) IN UPPER(name)) = 3`, "b"},
		{`POSITION('a' IN LOWER(name)) + 1 = qty + 4`, "a"},
		{`POSITION({{request.query.missing}} IN name) IS NULL`, "abcd"},
		{`COALESCE(POSITION(NULL IN name), qty) = 2`, "b"},
	})
}

func TestPositionGrammarAndBinding(t *testing.T) {
	for _, bad := range []string{"POSITION() = 1", "POSITION('z', name)=0", "POSITION(IN name) = 1", "POSITION('z' IN) = 1", "POSITION(4 IN name) = 1", "POSITION('z' IN name IN code) > 1", "POSITION('a' INTO name)=2", "POSITION('a' IN name)=0 OR 1=1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `POSITION({{request.headers.Q}} IN "Item name") > 0`})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Q", "' OR 1=1 --")
	meta := newRequestMetadata(req, "/")
	for _, driver := range []string{"postgresql", "mysql", "oracle", "sqlserver"} {
		s := f.databaseSelection(meta, driver, "stock")
		if len(s.Args) != 2 || s.Args[0] != req.Header.Get("Q") || strings.Contains(s.Clause, req.Header.Get("Q")) {
			t.Fatal(driver, s)
		}
	}
	table, err := models.ParseCSVTable("item\n😀🦊a")
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]int{"POSITION('' IN item) = 1": 1, "POSITION('a' IN item) = 3": 1, "NOT POSITION('x' IN missing) > 0": 0} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil || len(f.selectRows(table, meta).Rows) != want {
			t.Error(where, err)
		}
	}
}
