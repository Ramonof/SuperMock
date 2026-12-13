package rest

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

const routeSampleContract = `openapi: 3.0.3
paths:
  /orders/{id}:
    parameters:
      - {$ref: '#/components/parameters/OrderId'}
      - {name: id, in: query, required: true, schema: {type: integer, default: 2}}
    get:
      parameters:
        - {name: id, in: query, required: true, schema: {type: integer, default: 0}}
        - {name: free, in: query, schema: {type: string}}
        - {name: tag, in: query, required: true, examples: {one: {$ref: '#/components/examples/Tag'}}, schema: {type: string}}
      responses:
        '200':
          content:
            text/plain:
              examples: {a: {value: first}, b: {value: second}}
components:
  parameters:
    OrderId: {name: id, in: path, required: true, schema: {type: string, x-faker: id.uuid}}
  examples:
    Tag: {value: 'x & y'}
`

func TestGeneratedParameterRoutesServeEveryExample(t *testing.T) {
	store, status := importExampleDocumentWithQuery(t, routeSampleContract, "?generateParameters=true")
	if status != 200 || len(store.saved) != 2 {
		t.Fatal(status, store.saved)
	}
	store.stubs = store.saved
	service := newTestService(store)
	for i, stub := range store.saved {
		if !regexp.MustCompile(`^/orders/[a-f0-9-]{36}$`).MatchString(stub.Path) {
			t.Fatal(stub.Path)
		}
		var params map[string]string
		if json.Unmarshal([]byte(stub.QueryParams), &params) != nil || len(params) != 2 || params["id"] != "0" || params["tag"] != "x & y" {
			t.Fatal(params)
		}
		r := httptest.NewRequest("GET", "/projects/1"+stub.Path+"?id=0&free=any&tag="+url.QueryEscape(params["tag"]), nil)
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != 200 || w.Body.String() != []string{"first", "second"}[i] {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	original, status := importExampleDocument(t, routeSampleContract)
	if status != 200 || len(original.saved) != 1 || original.saved[0].Path != "/orders/{id}" || original.saved[0].QueryParams != "{}" {
		t.Fatal(status, original.saved)
	}
}

func TestGeneratedRouteRejectsInvalidOptionsAndCollisions(t *testing.T) {
	for _, tc := range []struct{ source, query string }{
		{routeSampleContract, "?generateParameters=yes"},
		{routeSampleContract, "?generateParameters=false&generateParameters=true"},
		{strings.Replace(routeSampleContract, "x-faker: id.uuid", "enum: [same]", 1), "?generateParameters=true"},
		{strings.Replace(routeSampleContract, "{type: integer, default: 0}", "{type: object, default: {nested: {key: value}}}", 1), "?generateParameters=true"},
		{strings.Replace(routeSampleContract, "value: 'x & y'", "value: false", 1), "?generateParameters=true"},
	} {
		store, status := importExampleDocumentWithQuery(t, tc.source, tc.query)
		if status != 400 || store.batchCalls != 0 {
			t.Fatal(status, store.saved)
		}
	}
}
