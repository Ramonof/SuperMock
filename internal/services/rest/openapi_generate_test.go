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

func TestOpenAPI31SchemaSamples(t *testing.T) {
	const tpl = `{"openapi":"3.1.0","info":{"title":"Example","version":"1"},"paths":{"/order":{"get":{"responses":{"200":{"description":"ok","content":{"application/json":{"schema":SCHEMA}}}}}}}}`
	for _, tc := range []struct{ schema, want string }{
		{`{"type":"integer","exclusiveMinimum":101,"exclusiveMaximum":103}`, "102"},
		{`{"type":["null","integer"],"minimum":3,"exclusiveMinimum":2,"exclusiveMaximum":4}`, "3"},
		{`{"type":"integer","exclusiveMinimum":-4,"exclusiveMaximum":-2,"maximum":-3}`, "-3"},
		{`{"type":"number","exclusiveMinimum":0.1,"exclusiveMaximum":0.3,"multipleOf":0.1}`, "0.2"},
		{`{"type":"integer","exclusiveMinimum":1,"exclusiveMaximum":2}`, ""},
		{`{"type":"array","prefixItems":[{"const":"ID"},{"type":"null"},{"type":"integer","examples":[7]}],"items":false}`, `["ID",null,7]`},
		{`{"type":"array"}`, "[]"},
		{`{"type":"array","items":false}`, "[]"},
		{`{"type":"array","items":false,"minItems":1}`, ""},
		{`{"type":"array","prefixItems":[{"const":7},false],"items":false}`, "[7]"},
		{`{"type":"object","properties":{"removed":false,"sku":{"const":"tea"}}}`, `{"sku":"tea"}`},
		{`{"type":"object","required":["removed"],"properties":{"removed":false}}`, ""},
		{`{"type":"array","minItems":999999}`, ""},
		{`{"type":"object","properties":{"active":{"const":false},"memo":{"type":["null","string"],"examples":["tea"]}}}`, `{"active":false,"memo":"tea"}`},
		{`{"type":"array","prefixItems":[{"$ref":"./other.yaml"}]}`, ""},
	} {
		store, status := importExampleDocument(t, strings.Replace(tpl, "SCHEMA", tc.schema, 1))
		if tc.want == "" {
			if status != 400 || store.batchCalls != 0 {
				t.Errorf("expected rejection before save for %s, got %d", tc.schema, status)
			}
		} else if status != 200 || len(store.saved) != 1 || store.saved[0].ResponseBody != tc.want {
			t.Errorf("schema %s: want %s, got %d %+v", tc.schema, tc.want, status, store.saved)
		}
	}
}

func TestOpenAPI31ParametersAndSpecError(t *testing.T) {
	const doc = `openapi: 3.1.1
info: {title: Orders, version: "1"}
paths:
  /order/{id}:
    get:
      parameters:
        - {in: path, name: id, required: true, schema: {type: integer, exclusiveMinimum: 20, exclusiveMaximum: 22}}
      responses:
        "200":
          description: Order
          content: {application/json: {schema: {const: ok}}}
        "400":
          description: Invalid
          content: {application/json: {schema: {const: invalid}}}
`
	store, status := importExampleDocumentWithQuery(t, doc, "?generateParameters=true")
	if status != 200 || len(store.saved) == 0 || store.saved[0].Path != "/order/21" {
		t.Fatalf("route: %d %+v", status, store.saved)
	}
	invalid := strings.Replace(doc, "schema: {type: integer", "example: 20, schema: {type: integer", 1)
	if bad, status := importExampleDocumentWithQuery(t, invalid, "?generateParameters=true"); status != 400 || bad.batchCalls != 0 {
		t.Fatalf("invalid parameter accepted: %d", status)
	}
	backend := &widgetStore{doc: doc, revision: 1, mode: "hard-spec", validateResponses: true}
	backend.stubs = store.saved
	service := New(nil, backend, backend, backend, backend)
	for _, tc := range []struct {
		id, body string
		status   int
	}{{"21", `"ok"`, 200}, {"20", `"invalid"`, 400}} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/order/"+tc.id, nil))
		if w.Code != tc.status || w.Body.String() != tc.body {
			t.Errorf("id %s: got %d %s", tc.id, w.Code, w.Body.String())
		}
	}
}
