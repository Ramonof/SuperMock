package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const generatedContract = `openapi: 3.0.3
info: {title: Shipment, version: "1"}
paths:
  /generated:
    get:
      responses:
        '201':
          description: Shipment
          content:
            application/json:
              schema: {$ref: '#/components/schemas/Shipment'}
components:
  schemas:
    Shipment:
      type: object
      required: [id, weight, state, sizes, secret]
      properties:
        id: {type: string, format: uuid}
        weight: {type: number, minimum: 1.25, maximum: 2.75, multipleOf: 0.25}
        state: {type: string, enum: [ready, packed]}
        label: {type: string, default: fragile}
        secret: {type: string, writeOnly: true}
        sizes:
          type: array
          minItems: 2
          maxItems: 2
          uniqueItems: true
          items: {type: integer, minimum: 7, maximum: 13, multipleOf: 1.5}
`

func TestGeneratedResponseSatisfiesStrictProjectContract(t *testing.T) {
	store, status := importExampleDocument(t, generatedContract)
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status, store.saved)
	}
	backend := &widgetStore{doc: generatedContract, revision: 1, validateResponses: true}
	backend.stubs = store.saved
	service := New(nil, backend, backend, backend, backend)
	for range 2 {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/generated", nil))
		if w.Code != 201 || w.Body.String() != store.saved[0].ResponseBody {
			t.Fatal(w.Code, w.Body.String())
		}
		var shipment struct {
			ID, Label string
			Sizes     []int
			Secret    *string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &shipment); err != nil || len(shipment.ID) != 36 || shipment.Label != "fragile" || len(shipment.Sizes) != 2 || shipment.Secret != nil {
			t.Fatal(shipment, err)
		}
	}
}

func TestSchemaSamplesRespectExamplesAndAbortBeforeSave(t *testing.T) {
	tpl := `{"openapi":"3.0.3","paths":{"/a":{"get":{"responses":{"200":{"content":{"application/json":{"example":true}}}}}},"/b":{"get":{"responses":{"200":{"content":{"application/json":MEDIA}}}}}}}`
	for _, tc := range []struct {
		media  string
		status int
		exact  string
	}{
		{`{"schema":{"type":"string","example":"supplied"}}`, 200, `"supplied"`},
		{`{"schema":{"type":"object","required":["a","b"],"allOf":[{"type":"object","properties":{"a":{"type":"boolean","default":false}}},{"type":"object","properties":{"b":{"type":"integer","example":0}}}]}}`, 200, `{"a":false,"b":0}`},
		{`{"example":null,"schema":{"type":"string"}}`, 200, `null`},
		{`{"schema":{"type":"array","minItems":500000,"items":{"type":"integer"}}}`, 400, ""},
		{`{"schema":{"type":"integer","enum":[9007199254740993]}}`, 400, ""},
		{`{"schema":{"type":"integer","minimum":1,"maximum":2,"multipleOf":5}}`, 400, ""},
		{`{"schema":{"$ref":"./other.yaml#/Item"}}`, 400, ""},
	} {
		store, status := importExampleDocument(t, strings.Replace(tpl, "MEDIA", tc.media, 1))
		if status != tc.status || status == 400 && store.batchCalls != 0 || status == 200 && (len(store.saved) != 2 || store.saved[1].ResponseBody != tc.exact) {
			t.Fatal(tc.media, status, store.saved)
		}
	}
}
