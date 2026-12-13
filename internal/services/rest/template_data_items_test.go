package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestDataItemsIterateFilteredRowsInBodyAndHeaders(t *testing.T) {
	binding := &models.CSVBinding{Name: "stock", Where: "qty > 0 ORDER BY qty DESC", AllowEmpty: true}
	stub := models.RestStub{ID: 1, Method: "GET", Path: "/items", Type: "template",
		RequestConditions: &models.RequestConditions{DataSource: binding},
		ResponseHeaders:   `{"X-Names":"{{#arrayJoin ',' data.items as |row|}}{{row.[item name]}}{{/arrayJoin}}"}`,
		ResponseBody:      `{{size data.items}}:{{#each data.items as |row i|}}{{i}}={{row.[item name]}}:{{row.qty}}{{#unless @last}}|{{/unless}}{{else}}empty{{/each}}`}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}},
		types: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}, data: "item name,qty\na,2\nb,0\nc,10"}
	service := New(nil, store, store, store, store)
	for _, example := range []struct{ data, body, header string }{
		{store.data, "2:0=c:10|1=a:2", "c,a"}, {"item name,qty\nb,0", "0:empty", ""},
	} {
		store.data = example.data
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/items", nil))
		if w.Code != 200 || w.Body.String() != example.body || w.Header().Get("X-Names") != example.header {
			t.Fatal(w.Code, w.Body, w.Header())
		}
	}
}

func TestDatabaseItemsRetainNestedValuesAndLoopBudget(t *testing.T) {
	var table models.CSVTable
	if err := table.AppendJSONRow([]byte(`{"details":{"ids":[9007199254740993]},"enabled":false}`)); err != nil {
		t.Fatal(err)
	}
	r := templateRenderer{rows: table}
	full, err := r.render(`{{{toJson data.items}}}`, 128)
	var compact bytes.Buffer
	if err != nil || json.Compact(&compact, []byte(full)) != nil || compact.String() != `[{"details":{"ids":[9007199254740993]},"enabled":false}]` {
		t.Fatal(full, err)
	}
	got, err := r.render(`{{#arrayJoin ',' data.items as |item|}}{{#each item.details.ids}}{{this}}{{/each}}/{{#if item.enabled}}on{{else}}off{{/if}}{{/arrayJoin}}`, 128)
	if err != nil || got != "9007199254740993/off" {
		t.Fatal(got, err)
	}
	r = templateRenderer{rows: models.CSVTable{Rows: make([][]string, 4097)}}
	if _, err := r.render(`{{#each data.items}}x{{/each}}`, 5000); err == nil {
		t.Fatal("accepted too many iterations")
	}
}
