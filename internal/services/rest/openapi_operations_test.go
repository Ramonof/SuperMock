package rest

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestContractOperationIndex(t *testing.T) {
	store := &widgetStore{doc: `openapi: 3.0.3
info: {title: Inventory, version: "1"}
paths:
  /z:
    post:
      operationId: addStock
      summary: Add stock
      deprecated: true
      x-key: private-token
      responses:
        '404': {description: Missing}
        '201': {description: Created}
    get:
      responses:
        '200': {description: Available}
  /a:
    $ref: '#/paths/~1z'
`, revision: 9007199254740993, mode: "none"}
	service := New(nil, store, store, store, store)
	router := mux.NewRouter()
	router.HandleFunc("/projects/{project_id}/openapi-contract", service.ManageOpenAPIContract)
	get := func(project string, want int) contractOperations {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/projects/"+project+"/openapi-contract?view=operations", nil))
		body := w.Body.String()
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" ||
			strings.Contains(body, "private-token") || strings.Contains(body, "description") || strings.Contains(body, "document") {
			t.Fatalf("status %d body %s", w.Code, body)
		}
		var got contractOperations
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Operations == nil {
				t.Fatal(err, body)
			}
		}
		return got
	}
	got := get("1", 200)
	if got.Revision != "9007199254740993" || len(got.Operations) != 4 {
		t.Fatalf("%+v", got)
	}
	for i, path := range []string{"/a", "/z"} {
		want := []contractOperation{
			{Path: path, Method: "GET", Responses: []string{"200"}, Line: 13, Column: 5},
			{Path: path, Method: "POST", OperationID: "addStock", Summary: "Add stock", Deprecated: true, Responses: []string{"201", "404"}, Line: 5, Column: 5},
		}
		if !reflect.DeepEqual(got.Operations[i*2:i*2+2], want) {
			t.Fatalf("got %+v, want %+v", got.Operations, want)
		}
	}
	if none := get("2", 200); none.Revision != "0" || len(none.Operations) != 0 {
		t.Fatal(none)
	}
	store.doc = `{"openapi":"3.0.3","info":{"title":"🌿","version":"1"},"paths":{"/a":{"get":{"responses":{"default":{"description":"ok"}}}}}}`
	store.revision++
	got = get("1", 200)
	expectedColumn := len([]rune(strings.Split(store.doc, `"get"`)[0])) + 1
	if got.Revision != "9007199254740994" || len(got.Operations) != 1 || got.Operations[0].Line != 1 ||
		got.Operations[0].Column != expectedColumn || got.Operations[0].Responses[0] != "default" {
		t.Fatal(got)
	}
	store.doc = "private-token: ["
	get("1", 422)
}
