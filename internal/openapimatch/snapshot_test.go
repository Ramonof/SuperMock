package openapimatch

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestSavedRequestShapeRetainsOpenAPI30Boundaries(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: Input, version: "1"}
paths:
  /orders:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema: {type: integer, minimum: 1, exclusiveMinimum: true, maximum: 3, exclusiveMaximum: true}
      responses:
        "200": {description: created}
`))
	if err != nil {
		t.Fatal(err)
	}
	shape, err := New(doc.OpenAPI, "/orders", "POST", doc.Paths.Value("/orders"), false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	var saved Rule
	if err = json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	snapshot, err := openapi3.NewLoader().LoadFromData(saved.Document)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Paths.Value("/orders").Post.Responses.Default() == nil {
		t.Fatal("missing default response in saved operation")
	}
	req := httptest.NewRequest("POST", "/orders", nil)
	req.Header.Set("Content-Type", "application/json")
	for _, body := range []string{"1", "2", "3"} {
		if saved.ValidBody(req, "/orders", "", []byte(body)) != (body == "2") {
			t.Fatalf("wrong match for %s", body)
		}
	}
}

func TestSavedRequestShapeOpenAPI31(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.1.1
info: {title: Input, version: "1"}
components:
  schemas:
    Code: {type: string, minLength: 2}
    Order:
      type: object
      required: [pair, code]
      properties:
        pair:
          type: array
          prefixItems:
            - {$ref: '#/components/schemas/Code', const: AA}
            - {$ref: '#/components/schemas/Code', const: BB}
          minItems: 2
        code: {$ref: '#/components/schemas/Code'}
paths:
  /orders:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Order'}
      responses:
        "200": {description: created}
`))
	if err != nil {
		t.Fatal(err)
	}
	shape, err := New(doc.OpenAPI, "/orders", "POST", doc.Paths.Value("/orders"), false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(shape)
	if err != nil {
		t.Fatal(err)
	}
	var saved Rule
	if err = json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/orders", nil)
	req.Header.Set("Content-Type", "application/json")
	for body, want := range map[string]bool{
		`{"pair":["AA","BB"],"code":"CC"}`: true,
		`{"pair":["AA","AA"],"code":"CC"}`: false,
		`{"pair":["BB","BB"],"code":"CC"}`: false,
		`{"pair":["AA","BB"],"code":"C"}`:  false,
	} {
		if saved.ValidBody(req, "/orders", "", []byte(body)) != want {
			t.Fatalf("wrong match for %s with %s", body, raw)
		}
	}
}
