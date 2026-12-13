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
