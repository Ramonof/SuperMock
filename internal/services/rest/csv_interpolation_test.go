package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

var combinedScalarCases = []struct{ where, want string }{
	{`name='{{request.headers.X-Start}}-{{request.query.q}}pot'`, "a"},
	{`name='iced-{{request.query.[br}}aces]}}'`, "b"},
	{`name='O''{{request.query.surname}}il'`, "c"},
	{`name='x{{request.query.percent}}1'`, "d"},
	{`name IN ('hot-{{request.query.q}}pot','iced-{{jsonPath request.body "$[''br}}aces'']"}}',NULL)`, "ab"},
	{`id BETWEEN '{{request.query.q}}a' AND '{{request.query.q}}b'`, ""},
	{`name NOT IN ('x{{request.query.missing}}','x21')`, ""},
	{`NOT name = 'iced-{{request.query.missing}}'`, ""},
	{`name IS NOT DISTINCT FROM 'iced-{{jsonPath request.body ''$.title''}}'`, "b"},
	{`name='hot-{{request.query.attack}}pot'`, ""},
}

func TestCombinedScalarFilters(t *testing.T) {
	meta := combinedLikeRequest(t)
	table, err := models.ParseCSVTable("id,name\na,hot-teapot\nb,iced-tea\nc,O'Neil\nd,x%1\ne,x21\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range combinedScalarCases {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		var got string
		for _, row := range f.selectRows(table, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.where, got, tc.want)
		}
	}
	for _, bad := range []string{"x{{request.foo}}", "x{{request.body}", "{{request.query.q}}{{}}", strings.Repeat("{{request.body}}", 256)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "name='a" + bad + "'"}); err == nil {
			t.Errorf("accepted %.55s", bad)
		}
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `name='x{{request.query.attack}}z'`})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		sel := f.databaseSelection(meta, driver, "stock")
		if len(sel.Args) != 1 || sel.Args[0] != "x' OR 1=1 --z" || strings.Contains(sel.Clause, "1=1") {
			t.Fatal(driver, sel)
		}
	}
}

func TestCombinedScalarBodyAndTypedValues(t *testing.T) {
	const where = `qty BETWEEN '1{{request.query.n}}' AND '2{{request.query.n}}' AND sku='{{request.headers.X-Start}}-{{jsonPath request.body "$.code"}}'`
	const body = `{"code":"green"}`
	req := httptest.NewRequest("POST", "/projects/1/check?n=2", strings.NewReader(body))
	req.Header.Set("X-Start", "tea")
	stub := models.RestStub{ID: 1, Name: "lookup", Path: "/check", Method: "POST", Type: "template", ResponseBody: "{{data.items.0.qty}}", RequestConditions: &models.RequestConditions{DataSource: &models.CSVBinding{Name: "stock", Where: where}}}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = mapping.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "qty,sku\n11,tea-green\n12,tea-blue\n20,tea-green\n24,tea-green", types: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}
	w := httptest.NewRecorder()
	New(nil, store, store, store, store).ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "20" {
		t.Fatal(w.Code, w.Body)
	}
	table, err := models.ParseCSVTable(store.data)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `sku='tea-{{jsonPath request.body "$.code"}}'`})
	if err != nil {
		t.Fatal(err)
	}
	matcher := journalCSV{filter: f, table: table}
	record := body
	ok, err := matcher.MatchRecord(context.Background(), models.RestRequestLog{RequestBody: &record})
	if !matcher.NeedsRequestBody() || !ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestDatabaseCombinedScalar(t *testing.T) {
	checkCombinedNameFilters(t, combinedScalarCases)
}

func TestCombinedScalarBoundaries(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `sku='x{{request.query.q}}'`})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{65535, 65536} {
		meta := newRequestMetadata(httptest.NewRequest("GET", "/?q="+strings.Repeat("x", n), nil), "/")
		sel := f.databaseSelection(meta, "postgresql", "stock")
		if len(sel.Args) != 1 || n == 65535 && sel.Args[0] != strings.Repeat("x", 65536) || n == 65536 && sel.Args[0] != nil {
			t.Errorf("length %d", n)
		}
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?q=%7B%7Brequest.method%7D%7D", nil), "/")
	if got := f.databaseSelection(meta, "mysql", "stock"); got.Args[0] != "x{{request.method}}" {
		t.Fatal(got)
	}
}
