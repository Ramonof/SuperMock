package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestConcatFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`id || ':' || LOWER(TRIM("name")) = 'a:tea'`, "a"},
		{`LOWER(TRIM(name) || '-' || id) IN ('tea-a', 'tea-' || 'b')`, "ab"},
		{`TRIM(name) = 'T' || {{request.query.suffix}} AND id = 'a'`, "a"},
		{`LOWER(TRIM(name)) || id = LOWER({{jsonPath request.body '$.item'}} || id)`, "ab"},
		{`CHAR_LENGTH(id || name) = 3`, "d"},
		{`POSITION(':' IN TRIM(name) || ':' || id) = 4`, "ab"},
		{`(id || '-' || TRIM(name)) LIKE 'c-Co%'`, "c"},
		{`id || {{request.query.missing}} IS NULL`, "abcd"},
		{`NOT(id || NULL = 'gone')`, ""},
		{`id IS DISTINCT FROM NULL || id`, "abcd"},
		{`id IN (NULL || 'x', 'a')`, "a"},
		{`id || '-' || id BETWEEN 'b-' AND 'c-z'`, "bc"},
		{`id <> 'd' ORDER BY LOWER(TRIM(name) || id) DESC NULLS LAST`, "bac"},
		{`id <> 'd' ORDER BY {{jsonPath request.body '$.item'}} || LOWER(TRIM(name)) || id, id`, "cab"},
		{`SUBSTRING('x' || (id || id) FROM 2 FOR 2) = 'aa'`, "a"},
	})
}

func TestConcatParameters(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "stock", Where: `name || ';' = {{request.query.q}} || '猫'`})
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=%27%20OR%201%3D1--", nil), "/")
	for _, driver := range []string{"postgresql", "mysql", "oracle", "sqlserver"} {
		s := f.databaseSelection(meta, driver, "stock")
		want := []any{";", "' OR 1=1--", "猫"}
		if driver == "oracle" {
			want = []any{";", ";", "' OR 1=1--", "猫", "' OR 1=1--", "猫"}
		}
		if !reflect.DeepEqual(s.Args, want) || strings.ContainsAny(s.Clause, "';猫") || strings.Contains(s.Clause, "1=1") {
			t.Errorf("%s: %+v", driver, s)
		}
	}
}

func TestConcatValidation(t *testing.T) {
	for _, bad := range []string{`name || = 'a'`, `name | id = 'a'`, `name || (SELECT id) = 'a'`, `name || id; DROP TABLE stock`, `'a' || 'b' = id`, `ORDER BY 'a' || 'b'`, `id = name ||`, `id + 1 = name || 'x'`, `name || id = qty + 1`, strings.Repeat("id || ", 260) + "id = 'a'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	table, err := (models.CSVSourceData{Contents: "name,qty\n" + strings.Repeat("a", 33000) + ",1", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, where := range []string{`NOT(name || qty = 'x')`, `NOT(name || missing = 'x')`, `name || name IS NOT NULL`, `NOT(name = 'x' || qty)`} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where})
		if err != nil {
			t.Fatal(err)
		}
		if len(f.selectRows(table, requestMetadata{}).Rows) != 0 {
			t.Errorf("unexpected match: %s", where)
		}
	}
}

func TestConcatLike(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`LOWER(name) LIKE '%' || LOWER({{request.query.q}}) || '%'`, "ab"},
		{`LOWER(name) NOT LIKE '%' || LOWER({{jsonPath request.body '$.item'}}) || '%'`, "cd"},
		{`name NOT LIKE '%' || {{request.query.absent}} || '%'`, ""},
		{`name NOT LIKE NULL || '%'`, ""},
		{`TRIM(name) LIKE 'Co' || 'co_'`, "c"},
		{`TRIM(name) || '%' LIKE 'Co' || '%!' || '%' ESCAPE '!'`, "c"},
		{`id LIKE LOWER('B')`, "b"},
	})
}

func TestConcatLikeBindings(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Kind: "database", Where: `name LIKE '%' || {{request.query.q}} || '%' ESCAPE '#'`})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		want  any
	}{
		{"%27%3B--%23%25%23_", "%';--!%!_%"},
		{strings.Repeat("a", maxLikeBytes-2), "%" + strings.Repeat("a", maxLikeBytes-2) + "%"},
		{strings.Repeat("a", maxLikeBytes-1), nil},
	} {
		meta := newRequestMetadata(httptest.NewRequest("GET", "/?q="+tc.query, nil), "/")
		for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
			s := f.databaseSelection(meta, driver, "stock")
			if len(s.Args) != 1 || s.Args[0] != tc.want || strings.Contains(s.Clause, ";--") {
				t.Errorf("%s query length %d: %.80s", driver, len(tc.query), s.Clause)
			}
		}
	}
	for _, bad := range []string{`name LIKE id || '%'`, `name LIKE LOWER(id)`, `name LIKE '%' || '!' ESCAPE '!'`, `name LIKE '%' ||`, `name LIKE '%' || '` + strings.Repeat("x", maxLikeBytes) + "'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: bad}); err == nil {
			t.Errorf("accepted %.80s", bad)
		}
	}
}
