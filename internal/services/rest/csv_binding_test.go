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
	types   models.CSVColumnTypes
	err     error
	reads   int
	project int
}

func (s *bindingTestStore) CSVContents(ctx context.Context, project int, name string) (models.CSVSourceData, error) {
	s.reads++
	s.project = project
	return models.CSVSourceData{Contents: s.data, ColumnTypes: s.types}, s.err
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

func TestTypedCSVRouteFilteringSortingAndTemplates(t *testing.T) {
	binding := &models.CSVBinding{Name: "source", Where: "ok = true AND score > '{{request.query.min}}' ORDER BY score", AllowEmpty: true}
	stub := models.RestStub{ID: 1, Method: "GET", Path: "/csv", Type: "template", ResponseBody: "{{{data.items}}}", RequestConditions: &models.RequestConditions{DataSource: binding}}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}},
		data:  "sku,score,ok\n001,10,true\n002,2,TRUE\n003,3,false\n004,,true",
		types: models.CSVColumnTypes{"score": {Type: "INTEGER"}, "ok": {Type: "BOOLEAN"}}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct{ query, want string }{
		{"?min=1", `[{"ok":true,"score":2,"sku":"002"},{"ok":true,"score":10,"sku":"001"}]`},
		{"?min=no", "[]"}, {"", "[]"},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/csv"+tc.query, nil))
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	binding.Where = "ORDER BY score DESC LIMIT 1"
	w := httptest.NewRecorder()
	service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/csv", nil))
	if w.Body.String() != `[{"ok":true,"score":null,"sku":"004"}]` {
		t.Fatal(w.Body.String())
	}
}

func TestCSVBetweenWithTypedBounds(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "item,qty\na,2\nb,3\nc,10\nd,11\ne,", ColumnTypes: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?max=10", nil), "/")
	for _, tc := range []struct{ where, want string }{
		{"qty BETWEEN 2 AND '{{request.query.max}}' ORDER BY qty DESC", "cba"},
		{"qty NOT BETWEEN 2 AND 10", "d"},
		{"NOT (qty BETWEEN 3 AND 10) AND item <> 'a'", "d"},
		{"qty BETWEEN 10 AND 2 OR item = 'b'", "b"},
		{"item BETWEEN 'a' AND 'b' AND qty > 2", "b"},
		{"qty BETWEEN 2 AND '{{request.query.missing}}'", ""},
		{"qty NOT BETWEEN 3 AND '{{request.query.missing}}'", "a"},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "source", Where: tc.where})
		if err != nil {
			t.Fatal(tc, err)
		}
		var got string
		for _, row := range f.selectRows(table, meta).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Fatalf("%s: got %q want %q", tc.where, got, tc.want)
		}
	}
	for _, bad := range []string{"qty BETWEEN 1", "qty BETWEEN 1 OR 2", "qty BETWEEN 1 AND", "qty BETWEEN 1 AND 'bad{{request.query.x}}'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "source", Where: bad}); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestCSVNullChecksDistinguishMissingCellsFromEmptyStrings(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "id,units sold,note\na,,\nb,0,\nc,2,sample", ColumnTypes: models.CSVColumnTypes{"units sold": {Type: "INTEGER"}}}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ where, want string }{
		{`"units sold" is null`, "a"},
		{`"units sold" IS NOT NULL AND "units sold" BETWEEN 0 AND 1`, "b"},
		{`NOT ("units sold" IS NOT NULL) OR id = 'c'`, "ac"},
		{"note IS NOT NULL", "abc"}, {"note IS NULL", ""},
		{"missing IS NULL", ""}, {"NOT missing IS NULL", ""},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "source", Where: tc.where})
		if err != nil {
			t.Fatal(tc, err)
		}
		var got string
		for _, row := range f.selectRows(table, requestMetadata{}).Rows {
			got += row[0]
		}
		if got != tc.want {
			t.Fatal(tc, got)
		}
	}
	for _, bad := range []string{"id IS", "id IS NOT", "id IS NULLS", "id IS NULL 'extra'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "source", Where: bad}); err == nil {
			t.Fatal(bad)
		}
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
	for _, q := range []string{"bad SQL", "x = '{{request.unknown}}'", "x = '1' OR", "LIMIT -1", "OFFSET " + strings.Repeat("9", 40)} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: q}); err == nil {
			t.Fatal("accepted", q)
		}
	}
}

func TestCSVBooleanPredicates(t *testing.T) {
	table, err := models.ParseCSVTable("sku,color,status,or\n01,green,live,A AND B\n02,red,live,O'Brien\n03,green,draft,NOT\n")
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/projects/1/items?color=red", nil), "/items")
	for _, tc := range []struct{ filter, ids string }{
		{"status = 'draft' OR color = '{{request.query.color}}' AND sku = '01'", "03"},
		{"(status = 'draft' OR color = '{{request.query.color}}') AND sku = '01'", ""},
		{"NOT (status = 'draft' OR color = 'red')", "01"},
		{"NOT NOT (color = 'green') ORDER BY sku DESC LIMIT 1 OFFSET 1", "01"},
		{"status = 'live' and (color = 'red' oR sku = '01') ORDER BY sku DESC", "02,01"},
		{`"or" = 'A AND B' OR "or" = 'O''Brien'`, "01,02"},
		{"NOT sku = '{{request.query.missing}}'", ""},
		{"sku = '{{request.query.missing}}' OR sku = '02'", "02"},
		{"NOT (sku = '{{request.query.missing}}' AND sku = '02')", "01,03"},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: tc.filter})
		if err != nil {
			t.Fatal(tc.filter, err)
		}
		rows := f.selectRows(table, meta)
		var ids []string
		for _, row := range rows.Rows {
			ids = append(ids, row[0])
		}
		if got := strings.Join(ids, ","); got != tc.ids {
			t.Errorf("%s: got %q, want %q", tc.filter, got, tc.ids)
		}
	}
	for _, invalid := range []string{"()", "NOT", "a='b')", "(a='b'", "a='b' AND OR z='c'", "a='b' ORphan='yes'", "a='b' LIMIT 1 AND z='c'", strings.Repeat("NOT ", 1000) + "a='b'", strings.Repeat("a='b' OR ", 300) + "a='b'"} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: invalid}); err == nil {
			t.Errorf("accepted invalid filter %.60q", invalid)
		}
	}
}

func TestCSVFilterUsesCandidatePathBindings(t *testing.T) {
	binding := &models.CSVBinding{Name: "catalog", Where: "sku = '{{request.path.code}}'"}
	first := models.RestStub{ID: 1, Name: "by second", Path: "/catalog/{name}/{code}", Method: "GET", Type: "template",
		RequestConditions: &models.RequestConditions{DataSource: binding}, ResponseBody: "second"}
	next := first
	next.ID, next.Name, next.Path, next.ResponseBody = 2, "by first", "/catalog/{code}/{name}", "{{data.items.0.title}} {{request.path.code}}"
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{first, next}}, data: "sku,title\n001,Tea\n"}
	w := httptest.NewRecorder()
	New(nil, store, store, store, store).ServeStub(w, httptest.NewRequest("GET", "/projects/1/catalog/001/missing", nil))
	if w.Code != 200 || w.Body.String() != "Tea 001" || store.reads != 1 {
		t.Fatal(w.Code, w.Body.String(), store.reads)
	}
}
