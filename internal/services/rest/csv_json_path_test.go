package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestCSVBodyJSONPathFiltersAndPreservesRequest(t *testing.T) {
	binding := &models.CSVBinding{Name: "stock", Where: `id IN ('{{jsonPath request.body "$.items[0].id"}}') AND enabled = '{{jsonPath request.body ''$.active''}}'`}
	stub := models.RestStub{ID: 1, Name: "lookup", Method: "POST", Path: "/stock", Type: "template", ResponseBody: `{{data.items.0.product}}/{{jsonPath request.body '$.items[0].id'}}`, RequestConditions: &models.RequestConditions{DataSource: binding}}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "id,product,enabled\n9007199254740993,tea,true\n10,milk,false\n", types: models.CSVColumnTypes{"id": {Type: "INTEGER"}, "enabled": {Type: "BOOLEAN"}}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		body, want string
		status     int
	}{
		{`{"active":true,"items":[{"id":9007199254740993}]}`, "tea/9007199254740993", 200},
		{`{"active":false,"items":[{"id":"10"}]}`, "milk/10", 200},
		{`{"active":null,"items":[{"id":10}]}`, "", 404},
		{`{"active":false,"items":[{"id":[10]}]}`, "", 404},
		{`{"active":false,"items":[{"id":{}}]}`, "", 404},
		{`{"active":false}`, "", 404},
		{`not JSON`, "", 404},
		{strings.Repeat("x", 1<<20+1), "", 413},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("POST", "/projects/1/stock", strings.NewReader(tc.body)))
		if w.Code != tc.status || tc.want != "" && w.Body.String() != tc.want {
			t.Errorf("got %d %s, want %d %s", w.Code, w.Body.String(), tc.status, tc.want)
		}
	}
}

func TestCSVBodyJSONPathParameterAndJournal(t *testing.T) {
	b := &models.CSVBinding{Name: "stock", Where: `NOT (sku <> '{{jsonPath request.body "$.sku"}}')`}
	filter, err := parseCSVFilter(b)
	if err != nil || filter.predicate.bodyFields()&csvJSONBody == 0 {
		t.Fatal(err)
	}
	var doc templateJSONDocument
	if err := doc.parse(`{"sku":"a'b"}`); err != nil {
		t.Fatal(err)
	}
	sel := filter.databaseSelection(requestMetadata{dataJSON: &doc}, "postgresql", "stock")
	if len(sel.Args) != 1 || sel.Args[0] != "a'b" || strings.Contains(sel.Clause, "a'b") {
		t.Fatal(sel)
	}
	table, err := models.ParseCSVTable("sku\ntea\n")
	if err != nil {
		t.Fatal(err)
	}
	match := journalCSV{table: table, filter: filter}
	for body, want := range map[string]bool{`{"sku":"tea"}`: true, `{"sku":"milk"}`: false, `{}`: false, "": false} {
		entry := models.RestRequestLog{}
		if body != "" {
			entry.RequestBody = &body
		}
		if got, err := match.MatchRecord(context.Background(), entry); err != nil || got != want {
			t.Fatal(body, got, err)
		}
	}
	for _, expr := range []string{`jsonPath request.body "$.items[*]"`, `jsonPath request.headers.x "$.id"`, `jsonPath request.body $.id`, `jsonPath request.body "$.id" extra`, `jsonPath request.body "id"`} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: "sku = '{{" + expr + "}}'"}); err == nil {
			t.Errorf("accepted %s", expr)
		}
	}
}
