package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestCSVLikePredicates(t *testing.T) {
	source := models.CSVSourceData{Contents: "id,name,qty\na,box,1\nb,b%x,2\nc,бар,3\nd,a.b,\ne,O'Neil,5\nf,\"first\nsecond\",6\n", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}
	table, err := source.Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=b%25x", nil), "/")
	for _, tc := range []struct{ where, want string }{
		{"name LIKE 'b_x'", "ab"},
		{"name NOT LIKE 'b%%' AND qty IS NOT NULL ORDER BY id LIMIT 2", "ce"},
		{"name LIKE 'b!%x' ESCAPE '!'", "b"},
		{"name LIKE 'b☆%x' ESCAPE '☆'", "b"},
		{"name LIKE 'б_р'", "c"},
		{"name LIKE 'a.b'", "d"},
		{"name LIKE 'O''N%'", "e"},
		{"name LIKE 'first_second'", "f"},
		{"name LIKE '{{request.query.q}}'", "ab"},
		{"name NOT LIKE '{{request.query.absent}}'", ""},
		{"name LIKE 'ox'", ""},
		{"name LIKE 'BOX'", ""},
		{"qty NOT LIKE '2'", "acef"},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc, err)
		}
		selected := f.selectRows(table, meta)
		var got string
		for _, row := range selected.Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %q want %q", tc.where, got, tc.want)
		}
	}
}

func TestLikeBindsPatternAndUsesExplicitDialectEscaping(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "name NOT LIKE '{{request.query.q}}' ESCAPE '#' AND id=1"})
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=%27ab%23%25%21%5B%5D%23_%25", nil), "/")
	for driver, placeholder := range map[string]string{"mysql": "?", "postgresql": "$1", "sqlserver": "@p1", "oracle": ":1"} {
		selection := f.databaseSelection(meta, driver, "stock")
		pattern := "'ab!%!![]!_%"
		if driver == "sqlserver" {
			pattern = "'ab!%!!![]!_%"
		}
		if len(selection.Args) != 2 || selection.Args[0] != pattern || !strings.Contains(selection.Clause, "LIKE "+placeholder+" ESCAPE '!'") || strings.Contains(selection.Clause, "ab") {
			t.Fatal(driver, selection)
		}
		missing := f.databaseSelection(requestMetadata{}, driver, "stock")
		if missing.Args[0] != nil {
			t.Fatal(driver, missing)
		}
	}
}

func TestLikeRejectsMalformedOrUnboundedPatterns(t *testing.T) {
	for _, q := range []string{"name LIKE 12", "name LIKE 'a' ESCAPE ''", "name LIKE 'a' ESCAPE 'xy'", "name LIKE 'a#' ESCAPE '#'", "name LIKE '%'; DELETE", "name LIKE '" + strings.Repeat("x", 4097) + "'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %.60s", q)
		}
	}
}
