package rest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

const mbLookupExample = `{"protocol":"http","stubs":[{"responses":[{"is":{
 "statusCode":"ROW['code']","headers":{"X-Value":"ROW[Name]","Content-Length":"0"},
 "body":{"ROW[Name]":"ROW[\"value\"]","other":["ROW['code']","ROW[unknown]","ROW","SECOND[Name]"],"literal":9007199254740993}},
 "behaviors":[
  {"lookup":{"key":{"from":"path","using":{"method":"regex","selector":"^/item/(.+)$"},"index":1},"fromDataSource":{"csv":{"path":"./stock.csv","keyColumn":"ID"}},"into":"ROW"}},
  {"wait":0},
  {"lookup":{"key":{"from":"body","using":{"method":"jsonpath","selector":"$.ids[*]"},"index":1},"fromDataSource":{"csv":{"path":"stock.csv","keyColumn":"ID"}},"into":"SECOND"}},
  {"copy":{"from":{"query":"tag"},"into":"NEXT","using":{"method":"regex","selector":".+"}}}
 ]}]}]}`

func mbLookupService(t *testing.T, src string) (*Rest, *bindingTestStore) {
	t.Helper()
	payload, n, err := PrepareMountebankImport([]byte(src), 1, 0)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	store := &bindingTestStore{testStore: &testStore{}}
	if out := importMB(store.testStore, string(payload), ""); out.Code != 200 || store.batchCalls != 1 {
		t.Fatal(out.Code, out.Body.String())
	}
	raw, err := json.Marshal(store.saved)
	if err != nil || json.Unmarshal(raw, &store.stubs) != nil {
		t.Fatal(err)
	}
	return New(nil, store, store, store, store), store
}

func TestMountebankLookupCSV(t *testing.T) {
	svc, store := mbLookupService(t, mbLookupExample)
	for _, name := range []string{"Pear", "Apple"} {
		store.data = "ID,Name,value,code\n001," + name + ",\"NEXT \"\"€\"\"\",202\n001,later,bad,503\n002,Grape,green,201\n"
		store.reads = 0
		req := httptest.NewRequest("POST", "/projects/4/item/001?tag=fruit", strings.NewReader(`{"ids":["001","002"]}`))
		out := httptest.NewRecorder()
		svc.ServeStub(out, req)
		if out.Code != 202 || out.Header().Get("X-Value") != name || out.Header().Get("Content-Length") != fmt.Sprint(out.Body.Len()) || store.reads != 1 || store.project != 4 {
			t.Fatal(out.Code, out.Header(), out.Body.String(), store.reads, store.project)
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, out.Body.Bytes()); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(compact.String(), `"`+name+`":"fruit \"€\""`) || !strings.Contains(compact.String(), `["202","ROW[unknown]","ROW","Grape"]`) || !strings.Contains(compact.String(), "9007199254740993") {
			t.Fatal(out.Body.String())
		}
	}
}

const mbLookupXML = `{"protocol":"http","stubs":[{"responses":[{"is":{"body":"R[Name]|R[name]|R['price']|R[empty]"},"_behaviors":{"lookup":{"key":{"from":"body","using":{"method":"xpath","selector":"//id/text()"}},"fromDataSource":{"csv":{"path":"stock.csv","keyColumn":"ID"}},"into":"R"}}}]}]}`

func TestMountebankLookupMissingAndExactKeys(t *testing.T) {
	svc, store := mbLookupService(t, mbLookupXML)
	const original = "R[Name]|R[name]|R['price']|R[empty]"
	for _, tc := range []struct {
		body, csv string
		err       error
		status    int
		want      string
	}{
		{"<id>Ab</id>", "ID,Name,price,empty\nAb,Tea,1.00,\n", nil, 200, "Tea|R[name]|1.00|"},
		{"<id>ab</id>", "ID,Name\nAb,Tea\n", nil, 200, original},
		{"<id>Ab</id>", "id,Name\nAb,Tea\n", nil, 200, original},
		{"<x/>", "ID,Name\nAb,Tea\n", nil, 200, original},
		{"<id>Ab</id>", "", sql.ErrNoRows, 200, original},
		{"<id>Ab</id>", "", errors.New("storage unavailable"), 500, ""},
	} {
		store.data, store.err = tc.csv, tc.err
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("POST", "/projects/4/item", strings.NewReader(tc.body)))
		if w.Code != tc.status || tc.status == 200 && w.Body.String() != tc.want {
			t.Errorf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}

func TestMountebankInvalidLookupIsAtomic(t *testing.T) {
	for _, pair := range [][2]string{
		{`"./stock.csv"`, `"../secret.csv"`}, {`"./stock.csv"`, `"/etc/passwd"`}, {`"./stock.csv"`, `"https://other.example/x"`},
		{`"index":1`, `"index":-1`}, {`"keyColumn":"ID"`, `"keyColumn":""`},
		{`"lookup":`, `"wait":1,"lookup":`}, {`"method":"regex"`, `"method":"bad"`},
	} {
		doc := strings.Replace(mbLookupExample, pair[0], pair[1], 1)
		store := &testStore{}
		if w := importMB(store, doc, ""); w.Code != 400 || store.batchCalls != 0 {
			t.Errorf("accepted %v: %d", pair, w.Code)
		}
	}
}
