package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestContractGeneratedResponseHeadersPassValidation(t *testing.T) {
	const doc = `openapi: 3.0.3
info: {title: Inventory, version: '1'}
paths:
  /stock:
    get:
      responses:
        default:
          description: Stock
          headers:
            X-Count: {$ref: '#/components/headers/Count'}
            X-Tags: {schema: {type: array, items: {type: string}}, examples: {sample: {$ref: '#/components/examples/Tags'}}}
            X-Optional: {schema: {type: string}}
            Content-Type: {schema: {type: string}, example: invalid}
          content:
            text/plain: {example: stock}
components:
  headers:
    Count: {required: true, schema: {type: integer, enum: [12]}}
  examples:
    Tags: {value: [east, west]}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 1 {
		t.Fatal(stubs, err)
	}
	stubs[0].ID = 1
	store := &widgetStore{doc: doc, revision: 1, validateResponses: true, mode: "hard"}
	store.stubs = stubs
	w := httptest.NewRecorder()
	New(nil, store, store, store, store).ServeStub(w, httptest.NewRequest("GET", "/projects/1/stock", nil))
	if w.Code != 200 || w.Body.String() != "stock" || w.Header().Get("X-Count") != "12" || w.Header().Get("X-Tags") != "east,west" || w.Header().Get("Content-Type") != "text/plain" || w.Header().Get("X-Optional") != "" {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
	bad := strings.Replace(doc, "required: true, schema:", "required: true, example: wrong, schema:", 1)
	if _, err := compileOpenAPIStubs([]byte(bad), 1, true, true); err == nil {
		t.Fatal("invalid header example accepted")
	}
}
