package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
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
	for _, q := range []string{"name LIKE 12", "name LIKE {{bad}}", "name LIKE {{request.query.q}}; DELETE", "name LIKE {{request.query.q}} ESCAPE 'ab'", "name LIKE 'a' ESCAPE ''", "name LIKE 'a' ESCAPE 'xy'", "name LIKE 'a#' ESCAPE '#'", "name LIKE '%'; DELETE", "name LIKE '" + strings.Repeat("x", 4097) + "'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %.60s", q)
		}
	}
}

var combinedLikeCases = []struct{ where, want string }{
	{"name LIKE '%{{request.query.q}}%'", "ab"},
	{"name LIKE {{request.query.pattern}}", "ab"},
	{"name NOT LIKE {{request.query.pattern}}", "cde"},
	{"name NOT LIKE {{request.query.absent}}", ""},
	{"name LIKE {{request.query.attack}}", ""},
	{`name LIKE {{jsonPath request.body '$.mask'}} ESCAPE '!' AND id = 'd'`, "d"},
	{`name LIKE {{jsonPath request.body '$.mask'}} ESCAPE '!'`, "d"},
	{"name LIKE '%{{request.query.[br}}aces]}}%'", "ab"},
	{`name LIKE '%{{jsonPath request.body "$[''br}}aces'']"}}%'`, "ab"},
	{"name NOT LIKE '%{{request.query.q}}%'", "cde"},
	{"name LIKE '{{request.headers.X-Start}}-{{request.query.q}}%'", "a"},
	{"name LIKE 'O''{{request.query.surname}}%'", "c"},
	{"name LIKE 'x!{{request.query.percent}}%' ESCAPE '!'", "d"},
	{"name LIKE '%{{request.query.missing}}%'", ""},
	{"name NOT LIKE 'x{{request.query.missing}}%'", ""},
	{"name LIKE 'x{{request.query.attack}}%'", ""},
	{`name LIKE '{{request.headers.X-Start}}-{{jsonPath request.body "$.title"}}%'`, "a"},
	{`name LIKE '%{{jsonPath request.body ''$.title''}}'`, "b"},
}

func combinedLikeRequest(t *testing.T) requestMetadata {
	t.Helper()
	req := httptest.NewRequest("GET", "/?q=tea&pattern=%25tea%25&br%7D%7Daces=tea&surname=Ne&percent=%25&attack=%27%20OR%201%3D1%20--", nil)
	req.Header.Set("X-Start", "hot")
	m := newRequestMetadata(req, "/")
	var doc templateJSONDocument
	if err := doc.parse(`{"title":"tea","br}}aces":"tea","mask":"x!%_"}`); err != nil {
		t.Fatal(err)
	}
	m.dataJSON = &doc
	return m
}

func TestCSVCombinedLike(t *testing.T) {
	table, err := models.ParseCSVTable("id,name\na,hot-teapot\nb,iced-tea\nc,O'Neil\nd,x%1\ne,x21\n")
	if err != nil {
		t.Fatal(err)
	}
	meta := combinedLikeRequest(t)
	for _, tc := range combinedLikeCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		if (f.predicate.bodyFields()&csvJSONBody != 0) != strings.Contains(tc.where, "jsonPath") {
			t.Error("body detection", tc.where)
		}
		var got string
		for _, row := range f.selectRows(table, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.where, got, tc.want)
		}
	}
}

func TestCombinedLikeLimitsAndParameters(t *testing.T) {
	for _, s := range []string{"%{{request.query.q}", "%{{request.body.unknown}}%", "%{{unknown}}%", "{{request.query.q}}{{}}", strings.Repeat("{{request.query.q}}", 256)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "name LIKE '" + s + "'"}); err == nil {
			t.Errorf("accepted %.55s", s)
		}
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "name NOT LIKE '%{{request.query.attack}}%'"})
	if err != nil {
		t.Fatal(err)
	}
	sel := f.databaseSelection(combinedLikeRequest(t), "postgresql", "stock")
	if len(sel.Args) != 1 || sel.Args[0] != "%' OR 1=1 --%" || strings.Contains(sel.Clause, "1=1") {
		t.Fatal(sel)
	}
	for _, n := range []int{4094, 4095} {
		m := newRequestMetadata(httptest.NewRequest("GET", "/?attack="+strings.Repeat("a", n), nil), "/")
		if _, ok := f.predicate.left.likePattern(m, ""); ok != (n == 4094) {
			t.Error(n)
		}
	}
}

func TestLikeRequestPatternLimit(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "name LIKE {{request.query.pattern}}"})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{maxLikeBytes, maxLikeBytes + 1} {
		pattern := strings.Repeat("a", size)
		meta := newRequestMetadata(httptest.NewRequest("GET", "/?pattern="+pattern, nil), "/")
		_, valid := f.predicate.likePattern(meta, "")
		sel := f.databaseSelection(meta, "postgresql", "stock")
		if valid != (size == maxLikeBytes) || len(sel.Args) != 1 || valid && sel.Args[0] != pattern || !valid && sel.Args[0] != nil {
			t.Fatalf("unexpected pattern binding at %d bytes", size)
		}
	}
}

func TestDatabaseCombinedLike(t *testing.T) {
	checkCombinedNameFilters(t, combinedLikeCases)
}

func checkCombinedNameFilters(t *testing.T, cases []struct{ where, want string }) {
	t.Helper()
	meta := combinedLikeRequest(t)
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + dbsource.QuoteIdentifier(driver, "id") + ",'hot-teapot' AS " + dbsource.QuoteIdentifier(driver, "name") + from
			for _, row := range []string{"'b','iced-tea'", "'c','O''Neil'", "'d','x%1'", "'e','x21'"} {
				data += " UNION ALL SELECT " + row + from
			}
			data += ") t"
			for _, tc := range cases {
				checkFilterRows(t, db, driver, data, meta, tc.where+" ORDER BY id", tc.want)
			}
		})
	}
}
