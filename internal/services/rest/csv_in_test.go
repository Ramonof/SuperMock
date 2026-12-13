package rest

import (
	"SuperStub/internal/domain/models"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCSVInUsesTypedValuesAndSQLNulls(t *testing.T) {
	binding := &models.CSVBinding{Name: "catalog", AllowEmpty: true}
	stub := models.RestStub{ID: 1, Method: "GET", Path: "/catalog", Type: "template", ResponseBody: "{{{data.items}}}", RequestConditions: &models.RequestConditions{DataSource: binding}}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}},
		data: "name,qty\na,01\nb,2\nc,3\nd,\n", types: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ where, want string }{
		{"qty IN (2, '{{request.query.n}}', 1) ORDER BY qty DESC", `[{"name":"b","qty":2},{"name":"a","qty":1}]`},
		{"qty NOT IN (1,2)", `[{"name":"c","qty":3}]`},
		{"qty IN (NULL, '{{request.query.missing}}', 2)", `[{"name":"b","qty":2}]`},
		{"qty NOT IN (NULL, 2)", "[]"},
		{"NOT qty IN (2, '{{request.query.missing}}')", "[]"},
		{"name IN ('b,c','c','a''b') OR qty IS NULL", `[{"name":"c","qty":3},{"name":"d","qty":null}]`},
		{"qty IN (3,2) AND name NOT IN ('c')", `[{"name":"b","qty":2}]`},
		{"qty IN (NULL)", "[]"},
	} {
		binding.Where = tc.where
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/catalog?n=01", nil))
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Errorf("%s: %d %s", tc.where, w.Code, w.Body.String())
		}
	}
}

func TestCSVInRejectsMalformedAndUnboundedLists(t *testing.T) {
	for _, q := range []string{"id IN ()", "id IN ('a',)", "id IN ('a' 'b')", "id IN (true", "id IN (SELECT id)", "id IN ('bad{{request.path}}')", "id IN (" + strings.Repeat("1,", 300) + "2)"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "source", Where: q}); err == nil {
			t.Errorf("accepted %.50q", q)
		}
	}
}
