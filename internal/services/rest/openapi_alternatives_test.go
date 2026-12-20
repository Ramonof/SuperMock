package rest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const openAPIAlternatives = `openapi: 3.0.3
paths:
  /items/{key}:
    get:
      parameters:
        - name: key
          in: path
          required: true
          schema:
            oneOf:
              - {type: string, enum: [ambiguous]}
              - {type: string, enum: [ambiguous], example: ambiguous}
              - {type: integer, example: 42}
      responses:
        '200':
          content:
            application/json:
              schema:
                type: object
                properties:
                  value:
                    anyOf:
                      - {type: integer, minimum: 1, maximum: 2, multipleOf: 5}
                      - {$ref: '#/components/schemas/Label'}
                  color:
                    oneOf:
                      - {type: string, enum: [red]}
                      - {type: string, example: blue}
                  sizes:
                    type: array
                    minItems: 3
                    uniqueItems: true
                    items:
                      anyOf:
                        - {type: integer, enum: [1]}
                        - {type: integer, enum: [2]}
                        - {type: integer, enum: [3]}
components:
  schemas:
    Label: {type: string, pattern: '^OK$'}
`

func TestOpenAPIAlternativesTryOtherBranches(t *testing.T) {
	store, status := importExampleDocumentWithQuery(t, openAPIAlternatives, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status)
	}
	stub := store.saved[0]
	var body struct {
		Value, Color string
		Sizes        []int
	}
	if stub.Path != "/items/42" || json.Unmarshal([]byte(stub.ResponseBody), &body) != nil || body.Value != "OK" || body.Color != "blue" || len(body.Sizes) != 3 || body.Sizes[0] != 1 || body.Sizes[1] != 2 || body.Sizes[2] != 3 {
		t.Fatal(stub.Path, stub.ResponseBody)
	}
}

func TestOpenAPIAlternativesRejectAmbiguousImport(t *testing.T) {
	src := strings.Replace(openAPIAlternatives, "example: blue", "example: red", 1)
	store, status := importExampleDocumentWithQuery(t, src, "?generateParameters=true")
	if status != 400 || store.batchCalls != 0 {
		t.Fatal(status, store.batchCalls)
	}
}

func TestOpenAPIAlternativeBudgets(t *testing.T) {
	second := openapi3.NewStringSchema()
	second.Example = "blue"
	s := openapi3.NewOneOfSchema(openapi3.NewStringSchema().WithEnum("red"), second)
	b := sampleBudget{nodes: 3, bytes: 6}
	value, err := b.generate(s, "")
	if err != nil || value != "blue" || b.bytes != 0 || b.nodes != 0 {
		t.Fatal(value, err, b)
	}
	for _, budget := range []sampleBudget{{nodes: 2, bytes: 10}, {nodes: 3, bytes: 4}, {nodes: 3, bytes: 10, alternativeChecks: 16 * maxSampleNodes}} {
		if _, err := budget.generate(s, ""); err != errSampleLimit {
			t.Fatal(err)
		}
	}
}
