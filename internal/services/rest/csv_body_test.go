package rest

import (
	"context"
	"encoding/base64"
	"io"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestCSVBodyRoutesAndPreservesStream(t *testing.T) {
	for _, tc := range []struct {
		where, body, expected string
		status                int
	}{
		{`sku = '{{request.body}}'`, "tea", "T/dGVh", 200},
		{`sku LIKE '%{{request.body}}%'`, "ea", "T/ZWE=", 200},
		{`sku IN ('{{request.bodyAsBase64}}')`, "\x00\xff", "B/AP8=", 200},
		{`sku = 'tea' AND EXISTS (SELECT 1 FROM data WHERE sku='{{request.body}}')`, "milk", "T/bWlsaw==", 200},
		{`sku = '{{request.body}}'`, "\x00\xff", "", 404},
		{`sku = '{{request.body}}'`, "tea' OR 'x'='x", "", 404},
		{`sku = '{{request.body}}'`, strings.Repeat("x", 1<<20+1), "", 413},
	} {
		stub := models.RestStub{ID: 1, Method: "POST", Path: "/check", Name: "body", Type: "template", ResponseBody: "{{data.items.0.label}}/{{request.bodyAsBase64}}", RequestConditions: &models.RequestConditions{DataSource: &models.CSVBinding{Name: "stock", Where: tc.where}}}
		mapping, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		stub, err = mapping.stub(1)
		if err != nil {
			t.Fatal(err)
		}
		store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "sku,label\ntea,T\nmilk,M\nAP8=,B\n"}
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).ServeStub(w, httptest.NewRequest("POST", "/projects/1/check", strings.NewReader(tc.body)))
		if w.Code != tc.status || tc.status == 200 && w.Body.String() != tc.expected {
			t.Errorf("%s got %d %.100s", tc.where, w.Code, w.Body.String())
		}
	}
}

func TestCSVBodySnapshotAndSQLParameters(t *testing.T) {
	const body = `{"sku":"O'Neil"}`
	req := httptest.NewRequest("POST", "/", strings.NewReader(body))
	meta := newRequestMetadata(req, "/")
	encoded := base64.StdEncoding.EncodeToString([]byte(body))
	for _, tc := range []struct {
		query  string
		fields csvBodyFields
		args   []any
	}{
		{`sku='tea'`, 0, []any{"tea"}},
		{`sku='{{request.body}}'`, csvTextBody, []any{body}},
		{`sku='{{request.bodyAsBase64}}' AND label='{{jsonPath request.body "$.sku"}}'`, csvBase64Body | csvJSONBody, []any{encoded, "O'Neil"}},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "items", Where: tc.query})
		if err != nil {
			t.Fatal(err)
		}
		if fields := f.predicate.bodyFields(); fields != tc.fields {
			t.Fatal(tc, fields)
		}
		previous := meta.dataBody
		if err := f.prepareRequest(&meta, req); err != nil {
			t.Fatal(err)
		}
		if tc.fields == 0 && meta.dataBody != nil || previous != nil && previous != meta.dataBody {
			t.Fatal("unexpected body read")
		}
		for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
			selection := f.databaseSelection(meta, driver, "items")
			if !reflect.DeepEqual(selection.Args, tc.args) || strings.Contains(selection.Clause, "O'Neil") || strings.Contains(selection.Clause, encoded) {
				t.Fatal(driver, selection)
			}
		}
	}
	if data, err := io.ReadAll(req.Body); err != nil || string(data) != body {
		t.Fatal(string(data), err)
	}
}

func TestCSVBodyJournal(t *testing.T) {
	table, err := models.ParseCSVTable("sku\ntea\nAP8=\ndGVh")
	if err != nil {
		t.Fatal(err)
	}
	raw := "tea"
	binary := []byte{0, 255}
	for _, tc := range []struct {
		where string
		entry models.RestRequestLog
		want  bool
	}{
		{`sku='{{request.body}}'`, models.RestRequestLog{RequestBody: &raw}, true},
		{`sku='{{request.bodyAsBase64}}'`, models.RestRequestLog{BinaryBody: &binary}, true},
		{`sku='{{request.bodyAsBase64}}'`, models.RestRequestLog{RequestBody: &raw}, true},
		{`sku='{{request.body}}'`, models.RestRequestLog{BinaryBody: &binary}, false},
		{`NOT sku='{{request.body}}'`, models.RestRequestLog{}, false},
		{`sku='{{request.body}}' OR sku='tea'`, models.RestRequestLog{}, true},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "items", Where: tc.where})
		if err != nil {
			t.Fatal(err)
		}
		matcher := journalCSV{filter: f, table: table}
		if !matcher.NeedsRequestBody() {
			t.Fatal(tc.where)
		}
		if got, err := matcher.MatchRecord(context.Background(), tc.entry); err != nil || got != tc.want {
			t.Fatal(tc, got, err)
		}
	}
}

func TestCSVBodyLiveParameters(t *testing.T) {
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			quote := func(s string) string { return dbsource.QuoteIdentifier(driver, s) }
			from := ""
			if driver == "oracle" {
				from = " FROM dual"
			}
			data := "(SELECT 'a' AS " + quote("id") + ", 'O''Neil' AS " + quote("sku") + from + " UNION ALL SELECT 'b', 'AP8='" + from + ") t"
			for _, tc := range []struct{ where, body, want string }{
				{`sku='{{request.body}}'`, "O'Neil", "a"},
				{`sku='{{request.bodyAsBase64}}'`, "\x00\xff", "b"},
				{`sku='{{request.body}}'`, "\x00\xff", ""},
			} {
				req := httptest.NewRequest("POST", "/", strings.NewReader(tc.body))
				meta := newRequestMetadata(req, "/")
				f, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: tc.where})
				if err != nil {
					t.Fatal(err)
				}
				if err := f.prepareRequest(&meta, req); err != nil {
					t.Fatal(err)
				}
				checkFilterRows(t, db, driver, data, meta, tc.where, tc.want)
			}
		})
	}
}
