package rest

import (
	"context"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestCSVExistsUsesFullSourceBeforePaging(t *testing.T) {
	binding := &models.CSVBinding{Name: "catalog", Where: `sku <> 'milk' AND EXISTS (SELECT 1 FROM data WHERE sku = '{{jsonPath request.body "$.required"}}' AND qty > 0) AND NOT EXISTS (SELECT * FROM data WHERE qty < 0) ORDER BY sku LIMIT 1 OFFSET 1`}
	stub := models.RestStub{ID: 1, Method: "POST", Path: "/order", Type: "template", ResponseBody: `{{data.items.0.sku}}`, RequestConditions: &models.RequestConditions{DataSource: binding}}
	store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "sku,qty\ntea,2\nmilk,1\nbeans,0\n", types: models.CSVColumnTypes{"qty": {Type: "INTEGER"}}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"required":"milk"}`, 200}, {`{"required":"beans"}`, 404}, {`{}`, 404}, {`{"required":"milk' OR qty=0"}`, 404},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("POST", "/projects/1/order", strings.NewReader(tc.body)))
		if w.Code != tc.want || tc.want == 200 && w.Body.String() != "tea" {
			t.Errorf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	if store.reads != 4 {
		t.Fatal("expected one snapshot per request", store.reads)
	}
}

func TestJournalExistsAndUnknown(t *testing.T) {
	table, err := (models.CSVSourceData{Contents: "sku\ntea\nmilk\n"}).Table()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		where string
		want  bool
	}{
		{`sku='tea' AND EXISTS (SELECT 1 FROM data WHERE sku='milk')`, true},
		{`sku='tea' AND EXISTS (SELECT 1 WHERE sku='milk')`, false},
		{`NOT EXISTS (SELECT 1 WHERE sku = '{{request.query.missing}}')`, true},
		{`NOT EXISTS (SELECT 1 FROM data WHERE sku = '{{request.query.missing}}')`, true},
		{`NOT EXISTS (SELECT 1 FROM data)`, false},
		{`EXISTS (SELECT 1) AND NOT EXISTS (SELECT 1 FROM data WHERE sku='coffee')`, true},
		{`exists(select 1 from DATA where sku='tea' and exists(select 1 from data where sku='milk'))`, true},
	} {
		f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Where: tc.where})
		if err != nil {
			t.Fatal(tc.where, err)
		}
		matcher := journalCSV{table: table, filter: f}
		ok, err := matcher.MatchRecord(context.Background(), models.RestRequestLog{})
		if err != nil || ok != tc.want {
			t.Error(tc.where, ok, err)
		}
	}
}

func TestExistsRejectsUnboundRelationsAndFragments(t *testing.T) {
	for _, where := range []string{
		"EXISTS (SELECT 1 FROM other)", "EXISTS (SELECT 1 FROM data.other)", "EXISTS (SELECT foo FROM data)",
		"EXISTS (SELECT 1 FROM data WHERE)", "EXISTS (SELECT 1 FROM data WHERE a=1",
		"EXISTS (SELECT 1 FROM data UNION SELECT 1)", "EXISTS (SELECT 1 FROM data); DELETE FROM data",
		"EXISTS (SELECT 1 FROM data WHERE sku='{{request.body.unknown}}')",
		strings.Repeat("EXISTS (SELECT 1 FROM data WHERE ", 66) + "x=1" + strings.Repeat(")", 66),
	} {
		if _, err := parseCSVFilter(&models.CSVBinding{Name: "stock", Where: where}); err == nil {
			t.Errorf("accepted %s", where)
		}
	}
}

func TestDatabaseExists(t *testing.T) {
	f, err := parseCSVFilter(&models.CSVBinding{Name: "catalog", Kind: "database", Where: `sku = 'tea' AND EXISTS (SELECT 1 FROM data WHERE sku = '{{request.query.sku}}' AND qty > 0) AND NOT EXISTS (SELECT 1 WHERE qty IS NULL)`})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql", "sqlserver", "oracle"} {
		t.Run(driver, func(t *testing.T) {
			table := "(SELECT 'tea' AS sku, 0 AS qty UNION ALL SELECT 'milk', 1)"
			if driver == "oracle" {
				table = `(SELECT 'tea' AS "sku", 0 AS "qty" FROM dual UNION ALL SELECT 'milk', 1 FROM dual)`
			}
			selection := func(query string) (string, []any) {
				meta := newRequestMetadata(httptest.NewRequest("GET", "/?sku="+query, nil), "/")
				sel := f.databaseSelection(meta, driver, table)
				return "SELECT t.sku FROM " + table + " t" + sel.Clause, sel.Args
			}
			valid, args := selection("milk")
			other, badArgs := selection("milk%27%20OR%201%3D1")
			if valid != other || !reflect.DeepEqual(args, []any{"tea", "milk", "0"}) || badArgs[1] != "milk' OR 1=1" || strings.Count(valid, table) != 2 || strings.Contains(valid, "FROM dual WHERE") != (driver == "oracle") {
				t.Fatal(valid, args, badArgs)
			}
			db := testFilterDB(t, driver)
			if driver == "oracle" {
				valid = strings.Replace(valid, "SELECT t.sku", `SELECT t."sku"`, 1)
			}
			var sku string
			if err := db.QueryRow(valid, args...).Scan(&sku); err != nil || sku != "tea" {
				t.Fatal(sku, err, valid)
			}
			rows, err := db.Query(valid, badArgs...)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			if rows.Next() || rows.Err() != nil {
				t.Fatal("unexpected result", rows.Err())
			}
		})
	}
}
