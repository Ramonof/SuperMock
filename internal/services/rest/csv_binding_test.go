package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type bindingTestStore struct {
	*testStore
	data    string
	err     error
	reads   int
	project int
}

func (s *bindingTestStore) CSVContents(ctx context.Context, project int, name string) (string, error) {
	s.reads++
	s.project = project
	return s.data, s.err
}

func TestCSVBindingRoutesAndRendersASingleSnapshot(t *testing.T) {
	priority := int32(1)
	binding := &models.CSVBinding{Name: "catalog", Where: "sku = '{{request.query.key}}' ORDER BY title DESC LIMIT 2"}
	stub := models.RestStub{ID: 10, Path: "/catalog", Name: "Catalog", Method: "GET", Priority: &priority, Type: "template", RequestConditions: &models.RequestConditions{DataSource: binding}, ResponseHeaders: `{"X-Title":"{{data.items.0.title}}"}`, ResponseBody: "{{{data.items}}}"}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub, {ID: 11, Path: "/catalog", Method: "GET", Type: "text", ResponseBody: "fallback"}}}, data: "sku,title\n001,Tea\n001,Water\n002,Juice\n"}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ query, want, header string }{
		{"?key=001", `[{"sku":"001","title":"Water"},{"sku":"001","title":"Tea"}]`, "Water"},
		{"?key=002", `[{"sku":"002","title":"Juice"}]`, "Juice"},
		{"?key=" + url.QueryEscape("001' OR '1'='1"), "fallback", ""},
		{"", "fallback", ""},
	} {
		store.reads = 0
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/4/catalog"+tc.query, nil))
		if w.Code != 200 || w.Body.String() != tc.want || w.Header().Get("X-Title") != tc.header || store.reads != 1 || store.project != 4 {
			t.Fatal(w.Code, w.Body.String(), w.Header(), store.reads, store.project)
		}
	}
	store.stubs = store.stubs[:1]
	store.err = sql.ErrNoRows
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/4/catalog", nil))
	if w.Code != 404 || store.logs[len(store.logs)-1].NearMisses[0].Differences[0] != "CSV source catalog" {
		t.Fatal(w.Code, store.logs)
	}
	binding.AllowEmpty = true
	w = httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/4/catalog", nil))
	if w.Code != 200 || w.Body.String() != "[]" {
		t.Fatal(w.Code, w.Body.String())
	}
	store.err = errors.New("storage unavailable")
	w = httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/4/catalog", nil))
	if w.Code != 500 {
		t.Fatal(w.Code)
	}
}

func TestCSVSelectionAndMappingRoundTrip(t *testing.T) {
	table, err := models.ParseCSVTable("First Name,rank\nA,1\nB,2\nC,3\n")
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/projects/1/people/B", nil), "/people/B")
	for _, tc := range []struct {
		where, first string
		count        int
	}{
		{"", "A", 3}, {`"first name" = '{{request.path.[1]}}'`, "B", 1}, {"rank >= '1' ORDER BY rank DESC LIMIT 1 OFFSET 1", "B", 1},
		{"ORDER BY rank OFFSET 100", "", 0}, {"LIMIT 0", "", 0}, {"missing = 'abc'", "", 0},
	} {
		b := &models.CSVBinding{Name: "catalog", Where: tc.where, AllowEmpty: true}
		f, err := parseCSVFilter(b)
		if err != nil {
			t.Fatal(tc, err)
		}
		rows := f.selectRows(table, meta)
		part := templatePart{}
		if err := part.parseTemplateField("data.items.0.[first name]"); err != nil {
			t.Fatal(err)
		}
		v, err := csvTemplateValue(rows, part, 100)
		if err != nil || len(rows.Rows) != tc.count || v != tc.first {
			t.Fatal(tc, rows, v, err)
		}
		stub := models.RestStub{Method: "GET", Path: "/people", Name: "lookup", Type: "template", ResponseBody: "{{data.items.0.[first name]}}", RequestConditions: &models.RequestConditions{DataSource: b}}
		m, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		out, err := m.stub(1)
		if err != nil || out.CSVBinding() == nil || *out.CSVBinding() != *b {
			t.Fatal(out, err)
		}
		data, err := json.Marshal(variantFromStub(stub))
		var variant openAPIVariant
		if err != nil || json.Unmarshal(data, &variant) != nil || *variant.Conditions.DataSource != *b {
			t.Fatal(string(data), err)
		}
	}
	for _, q := range []string{"bad SQL", "x = '{{request.unknown}}'", "x = '1' OR y = '2'", "LIMIT -1", "OFFSET " + strings.Repeat("9", 40)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: q}); err == nil {
			t.Fatal("accepted", q)
		}
	}
}
