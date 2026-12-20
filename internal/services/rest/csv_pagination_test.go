package rest

import (
	"context"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

const dynamicPage = `id >= 'a' ORDER BY id LIMIT {{request.query.take}} OFFSET {{jsonPath request.body "$.skip"}}`

func TestDynamicPageAcrossSources(t *testing.T) {
	table, err := models.ParseCSVTable("id\nd\nc\na\nb")
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: dynamicPage})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/?take=02", strings.NewReader(`{"skip":1}`))
	meta := newRequestMetadata(req, "/")
	if err = f.prepareRequest(&meta, req); err != nil {
		t.Fatal(err)
	}
	got := f.selectRows(table, meta).Rows
	if len(got) != 2 || got[0][0] != "b" || got[1][0] != "c" {
		t.Fatal(got)
	}
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			sel := f.databaseSelection(meta, driver, "stock")
			limit, offset := 1, 2
			if driver == "sqlserver" || driver == "oracle" {
				limit, offset = 2, 1
			}
			if len(sel.Args) != 3 || sel.Args[0] != "a" || sel.Args[limit] != int64(2) || sel.Args[offset] != int64(1) {
				t.Fatal(sel)
			}
			db := testFilterDB(t, driver)
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'd' AS " + dbsource.QuoteIdentifier(driver, "id") + from
			for _, id := range []string{"c", "a", "b"} {
				data += " UNION ALL SELECT '" + id + "'" + from
			}
			checkFilterRows(t, db, driver, data+") t", meta, dynamicPage, "bc")
		})
	}
}

func TestDynamicPageRunnerAndJournal(t *testing.T) {
	table, err := models.ParseCSVTable("id\na\nb\nc")
	if err != nil {
		t.Fatal(err)
	}
	sources := PlaybackSources{"stock": func() (models.CSVTable, bool) { return table, true }}
	compiled, err := CompilePlaybackDataQuery([]byte(`{"name":"data-exists","parameters":{"id":"stock","query":"ORDER BY id LIMIT {{request.headers.X-Size}} OFFSET {{request.query.from}}"}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ size, from, want string }{
		{"1", "1", `[{"id":"b"}]`}, {"2", "1", `[{"id":"b"},{"id":"c"}]`}, {"0", "0", ""}, {"2", "-1", ""}, {"", "0", ""}, {"2", "9", ""},
	} {
		r := httptest.NewRequest("GET", "/?from="+tc.from, nil)
		if tc.size != "" {
			r.Header.Set("X-Size", tc.size)
		}
		got, err := compiled.Rows(sources, r, nil, nil)
		if err != nil || got != tc.want {
			t.Errorf("%+v: %q %v", tc, got, err)
		}
	}
	filter, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: `LIMIT {{jsonPath request.body '$.size'}} OFFSET {{request.query.skip}}`})
	if err != nil {
		t.Fatal(err)
	}
	m := journalCSV{table: table, filter: filter}
	if !m.NeedsRequestBody() {
		t.Fatal("journal would omit body")
	}
	for _, tc := range []struct {
		body, skip string
		want       bool
	}{{`{"size":1}`, "2", true}, {`{"size":2}`, "3", false}, {`{"size":0}`, "0", false}, {"{}", "0", false}, {`{"size":1}`, "", false}} {
		entry := models.RestRequestLog{RequestBody: &tc.body, RequestFields: &models.JournalFields{Query: url.Values{"skip": {tc.skip}}}}
		got, err := m.MatchRecord(context.Background(), entry)
		if err != nil || got != tc.want {
			t.Errorf("%+v: %v %v", tc, got, err)
		}
	}
}

func TestDynamicPageRejectsInvalidBounds(t *testing.T) {
	table, _ := models.ParseCSVTable("id\na\nb")
	for _, q := range []string{"LIMIT {{request.query.n}}", "OFFSET {{request.query.n}}", "LIMIT 2 OFFSET {{request.query.n}}"} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q})
		if err != nil {
			t.Fatal(q, err)
		}
		for _, raw := range []string{"", "-1", "+1", " 1", "1.0", "1e0", "9223372036854775808", "2 OFFSET 0", "2; SELECT", "{{request.method}}"} {
			meta := newRequestMetadata(httptest.NewRequest("GET", "/?n="+url.QueryEscape(raw), nil), "/")
			if rows := f.selectRows(table, meta).Rows; len(rows) != 0 {
				t.Fatal(q, raw, rows)
			}
			if sel := f.databaseSelection(meta, "postgresql", "stock"); !sel.Empty {
				t.Fatal(q, raw, sel)
			}
		}
	}
	for _, q := range []string{"LIMIT {{unknown}}", "OFFSET {{request.query.n}", "LIMIT -1", "LIMIT {{request.query.n}}+1", "LIMIT {{request.query.n}} OFFSET", "OFFSET 0 LIMIT 3", "LIMIT {{jsonPath request.body '$.*'}}", "LIMIT {{request.query.n}} LIMIT 1"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: q}); err == nil {
			t.Errorf("accepted %s", q)
		}
	}
}
