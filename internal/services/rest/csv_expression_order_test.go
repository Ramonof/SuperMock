package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestComputedOrderFilters(t *testing.T) {
	checkStringNumbers(t, []stringNumberCase{
		{`ORDER BY POSITION(UPPER({{jsonPath request.body '$.item'}}) IN UPPER(name)) DESC, id DESC`, "abdc"},
		{`ORDER BY CHAR_LENGTH(name), qty DESC`, "dbac"},
		{`ORDER BY ABS(qty - {{request.query.target}}) NULLS LAST, qty DESC`, "cbda"},
		{`ORDER BY qty / (qty - 2) NULLS FIRST, id`, "badc"},
		{`qty > 1 ORDER BY CHAR_LENGTH(TRIM(name)) DESC, qty LIMIT 1 OFFSET 1`, "b"},
		{`ORDER BY NULLIF(qty,2) DESC NULLS LAST`, "dcab"},
		{`ORDER BY MOD(qty,2), CHAR_LENGTH(name) DESC, TRIM(LOWER(name)), id`, "bdca"},
		{`ORDER BY qty * -1 LIMIT 2`, "dc"},
	})
}

func TestComputedOrderCSV(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,price,qty\na,2.01,2\nb,1.005,4\nc,,1\nd,2.010000000000001,2", ColumnTypes: models.CSVColumnTypes{"price": {Type: "DECIMAL"}, "qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for where, want := range map[string]string{
		"ORDER BY price * qty NULLS LAST":                        "abdc",
		"ORDER BY price * qty NULLS FIRST, price + 0":            "cbad",
		"ORDER BY ROUND(price,1), price*qty DESC NULLS LAST, id": "bdac",
		"ORDER BY price + missing":                               "",
		"ORDER BY id + 1":                                        "",
		"ORDER BY CHAR_LENGTH(price)":                            "",
		"ORDER BY qty - {{request.query.missing}}, id DESC":      "dcba",
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: where})
		if err != nil {
			t.Fatal(where, err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != want || table.Rows[0][0] != "a" {
			t.Error(where, got, want)
		}
	}
	for _, bad := range []string{"1", "qty +", "price / 0; SELECT 1", "ABS(3)", "{{request.query.column}}", "ROUND(qty, name)", "qty = 2", "qty ** 3", "LOWER(name) + 1", "qty * 2 AS amount", strings.Repeat("ABS(", 65) + "qty" + strings.Repeat(")", 65)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: "ORDER BY " + bad}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestComputedOrderRunnerRequest(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "code,price\na,4.20\nb,2.80\nc,4.10", ColumnTypes: models.CSVColumnTypes{"price": {Type: "DECIMAL"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	sources := PlaybackSources{"stock": func() (models.CSVTable, bool) { return table, true }}
	q, err := CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"stock","query":"ORDER BY ABS(price - {{jsonPath request.body '$.target'}}) NULLS LAST, code LIMIT 1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ target, code string }{{"4.11", "c"}, {"3", "b"}, {"4.15", "a"}} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"target":`+tc.target+`}`))
		got, err := q.Rows(sources, r, nil, nil)
		if err != nil || !strings.Contains(got, `"code":"`+tc.code+`"`) || strings.Count(got, `"code"`) != 1 {
			t.Error(tc, got, err)
		}
	}
}
