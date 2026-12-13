package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

const errorContract = `openapi: 3.0.3
info: {title: Inventory, version: '1'}
paths:
  /orders/{id}:
    parameters:
      - {in: path, name: id, required: true, schema: {type: string, enum: [abc]}}
    post:
      parameters:
        - {in: header, name: X-Region, required: true, schema: {type: string, enum: [east]}}
      requestBody: {$ref: '#/components/requestBodies/Order'}
      responses:
        201: {description: Created, content: {text/plain: {example: created}}}
        422:
          description: Invalid order
          content:
            text/plain:
              examples:
                first: {value: invalid}
                second: {value: rejected}
components:
  requestBodies:
    Order:
      required: true
      content:
        application/json:
          schema: {$ref: '#/components/schemas/Order'}
  schemas:
    Order:
      type: object
      required: [quantity]
      properties:
        quantity: {type: integer, minimum: 1}
        child: {$ref: '#/components/schemas/Order'}
`

func TestContract422MatchesStoredRequestShape(t *testing.T) {
	stubs, err := compileOpenAPIStubs([]byte(errorContract), 1, true, true)
	if err != nil || len(stubs) != 2 {
		t.Fatal(stubs, err)
	}
	failure := stubs[1]
	if keys := failure.RequestConditions.OpenAPIRequestError.PreviousExampleKeys; len(keys) != 2 || keys[0] != *openAPISourceKey("/orders/{id}", "POST", "422", "text/plain", "first") || keys[1] != *openAPISourceKey("/orders/{id}", "POST", "422", "text/plain", "second") {
		t.Fatal("missing source identities of earlier examples", keys)
	}
	if failure.ResponseStatus != 422 || (failure.ResponseBody != "invalid" && failure.ResponseBody != "rejected") {
		t.Fatal(failure)
	}
	// Exercise both JSONB and mapping round-trips before dispatch without a project contract.
	wire, err := mappingFromStub(failure)
	if err != nil {
		t.Fatal(err)
	}
	failure, err = wire.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(failure.RequestConditions)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "Invalid order") {
		t.Fatal("saved unrelated response data")
	}
	var conditions models.RequestConditions
	if err := json.Unmarshal(data, &conditions); err != nil {
		t.Fatal(err)
	}
	failure.RequestConditions = &conditions
	stubs[1] = failure
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		id, region, body, media string
		status                  int
	}{
		{"abc", "east", `{"quantity":2,"child":{"quantity":1}}`, "application/json", 201},
		{"abc", "east", `{"quantity":0}`, "application/json", 422},
		{"other", "", `{"quantity":1,"child":{}}`, "application/json", 422},
		{"other", "", `{"quantity":1}`, "application/json", 404},
		{"abc", "east", "", "application/json", 422},
		{"abc", "east", `{}{}`, "application/json", 422},
		{"abc", "east", `{"quantity":2}`, "text/plain", 422},
	} {
		r := httptest.NewRequest("POST", "/projects/1/orders/"+tc.id, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.media)
		if tc.region != "" {
			r.Header.Set("X-Region", tc.region)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || (tc.status == 422 && w.Body.String() != failure.ResponseBody) {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}

func TestContract400CombinesParameterAndBodyErrors(t *testing.T) {
	doc := strings.Replace(errorContract, "        422:", "        400: {description: Bad, content: {text/plain: {example: bad}}}\n        422:", 1)
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil || len(stubs) != 3 {
		t.Fatal(stubs, err)
	}
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		id, region, body string
		status           int
	}{
		{"abc", "east", `{"quantity":2}`, 201},
		{"abc", "east", `{}`, 422},
		{"abc", "", "", 400},
		{"abc", "west", `{}`, 400},
		{"other", "east", `{}`, 400},
		{"abc", "west", `{"quantity":2}`, 404},
	} {
		r := httptest.NewRequest("POST", "/projects/1/orders/"+tc.id, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		if tc.region != "" {
			r.Header.Set("X-Region", tc.region)
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status || (tc.status == 400 && w.Body.String() != "bad") {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body)
		}
	}
}

func TestContract400ChecksOnlyDeclaredInput(t *testing.T) {
	const doc = `openapi: 3.0.3
info: {title: Orders, version: '1'}
paths:
  /filters:
    parameters:
      - {in: query, name: count, required: true, schema: {type: integer, minimum: 9}}
    get:
      parameters:
        - {in: query, name: count, schema: {type: integer, minimum: 1}}
      responses:
        200: {description: Stock}
        400: {description: Bad filter}
  /body:
    post:
      requestBody:
        content:
          application/json: {schema: {type: string}}
      responses:
        200: {description: Stock}
        400: {description: Bad input}
        422: {description: Invalid body}
`
	stubs, err := compileOpenAPIStubs([]byte(doc), 1, true, true)
	if err != nil {
		t.Fatal(err)
	}
	for i := range stubs {
		stubs[i].ID = i + 1
	}
	service := newTestService(&testStore{stubs: stubs})
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/filters?count=2", "", 200}, {"GET", "/filters", "", 400}, {"GET", "/filters?count=0", strings.Repeat("x", 2<<20), 400},
		{"POST", "/body", `"ok"`, 200}, {"POST", "/body", "{}", 422}, {"POST", "/body", "", 422},
	} {
		r := httptest.NewRequest(tc.method, "/projects/1"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.path, w.Code, w.Body)
		}
	}
}
