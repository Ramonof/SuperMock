package rest

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestUnquotedRequestOperands(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,qty,enabled\na,2,true\nb,5,false\nc,6,true\nd,,", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}, "enabled": {Type: "BOOLEAN"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/?n=2&active=true&code=b&br%7D%7Daces=6", strings.NewReader(`{"max":5,"min":2}`))
	meta := newRequestMetadata(req, "/")
	for _, tc := range []struct{ query, want string }{
		{`enabled={{request.query.active}}`, "ac"},
		{`qty IN ({{request.query.n}}, {{jsonPath request.body '$.max'}}, NULL)`, "ab"},
		{`qty BETWEEN {{jsonPath request.body "$.min"}} AND {{jsonPath request.body '$.max'}}`, "ab"},
		{`qty IS NOT DISTINCT FROM {{request.query.missing}}`, "d"},
		{`NOT qty = {{request.query.missing}}`, ""},
		{`id={{request.query.code}}`, "b"},
		{`qty={{request.query.[br}}aces]}}`, "c"},
		{`qty = {{request.query.n}} * 3`, "c"},
		{`{{request.query.n}} + qty > {{jsonPath request.body "$.max"}}`, "bc"},
		{`COALESCE(qty, {{request.query.n}}) = 2`, "ad"},
		{`qty = 1 + {{request.query.n}} * 2`, "b"},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.query})
		if err != nil {
			t.Errorf("%s: %v", tc.query, err)
			continue
		}
		if err := f.prepareRequest(&meta, req); err != nil {
			t.Fatal(err)
		}
		var ids string
		for _, row := range f.selectRows(table, meta).Rows {
			ids += row[0]
		}
		if ids != tc.want {
			t.Errorf("%s: got %q want %q", tc.query, ids, tc.want)
		}
	}
	for _, q := range []string{"id={{request.query.x}", "id={{unknown}}", "qty IN ({{request.query.x}},)", "qty>{{request.query.x}}abc", "id={{request.query.x}} {{request.query.y}}", "qty={{jsonPath request.body '$.*'}}", "{{request.query.x}}=1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
}

func TestUnquotedBindingsUseParameters(t *testing.T) {
	meta := combinedLikeRequest(t)
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `name={{request.query.attack}} OR name IN ({{request.headers.X-Start}},{{request.query.q}})`})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		s := f.databaseSelection(meta, driver, "stock")
		if strings.Contains(s.Clause, "1=1") || !reflect.DeepEqual(s.Args, []any{"' OR 1=1 --", "hot", "tea"}) {
			t.Fatal(s)
		}
	}
}

func TestUnquotedNumericFilters(t *testing.T) {
	checkNumericFunctions(t, []numericFilterCase{
		{`units = {{request.query.divisor}}`, "ab"},
		{`units IN ({{request.query.divisor}},3)`, "abd"},
		{`amount BETWEEN -{{request.query.divisor}} AND {{request.query.divisor}}`, "f"},
		{`amount / {{request.query.divisor}} > 2`, "ac"},
		{`units = {{request.query.divisor}} + 1`, "d"},
		{`amount IS NOT DISTINCT FROM {{request.query.missing}}`, "d"},
	})
}
