package rest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const petDiscriminator = `openapi: 3.0.3
paths:
  /pets:
    get:
      responses:
        '200':
          content:
            application/json:
              schema:
                type: array
                minItems: 2
                items:
                  oneOf:
                    - {$ref: '#/components/schemas/Cat'}
                    - {$ref: '#/components/schemas/Dog'}
                  discriminator:
                    propertyName: kind
                    mapping: {cat: '#/components/schemas/Cat', dog: '#/components/schemas/Dog'}
components:
  schemas:
    Base:
      type: object
      required: [kind]
      properties:
        kind: {type: string}
    Cat:
      allOf:
        - {$ref: '#/components/schemas/Base'}
        - type: object
          required: [meows]
          properties: {meows: {type: boolean, example: true}}
    Dog:
      type: object
      required: [kind, barks]
      properties: {kind: {type: string}, barks: {type: boolean, example: true}}
`

func TestOpenAPIDiscriminatorImport(t *testing.T) {
	for _, union := range []string{"oneOf", "anyOf"} {
		for _, implicit := range []bool{false, true} {
			doc := strings.Replace(petDiscriminator, "oneOf:", union+":", 1)
			cat, dog := "cat", "dog"
			if implicit {
				doc = strings.Replace(doc, "mapping: {cat: '#/components/schemas/Cat', dog: '#/components/schemas/Dog'}", "", 1)
				cat, dog = "Cat", "Dog"
			}
			store, status := importExampleDocument(t, doc)
			if status != 200 || len(store.saved) != 1 {
				t.Fatalf("%s implicit=%v: %d", union, implicit, status)
			}
			var values []struct {
				Kind         string
				Meows, Barks bool
			}
			if err := json.Unmarshal([]byte(store.saved[0].ResponseBody), &values); err != nil || len(values) != 2 || values[0].Kind != cat || !values[0].Meows || values[1].Kind != dog || !values[1].Barks {
				t.Fatal(err, values)
			}
		}
	}
}

func TestOpenAPIDiscriminatorRespectsSchemaLiterals(t *testing.T) {
	doc := strings.ReplaceAll(petDiscriminator, "kind: {type: string}", "kind: {type: string, example: fish}")
	store, status := importExampleDocument(t, doc)
	if status != 400 || store.batchCalls != 0 {
		t.Fatal(status, store.batchCalls)
	}
	doc = strings.Replace(doc, "example: fish", "example: cat", 1)
	store, status = importExampleDocument(t, doc)
	if status != 200 || len(store.saved) != 1 || strings.Count(store.saved[0].ResponseBody, `"kind":"cat"`) != 2 {
		t.Fatal(status, store.saved)
	}
}

func TestOpenAPIDiscriminatorCopiesValuesAndChecksSize(t *testing.T) {
	branch := &openapi3.SchemaRef{Ref: "#/components/schemas/Test", Value: openapi3.NewObjectSchema()}
	tag := &openapi3.Discriminator{PropertyName: "kind"}
	src := map[string]any{}
	b := sampleBudget{bytes: 7}
	if _, err := b.discriminatedValue(tag, branch, src); err != errSampleLimit {
		t.Fatal(err)
	}
	b.bytes = 8
	value, err := b.discriminatedValue(tag, branch, src)
	if err != nil || len(src) != 0 || value.(map[string]any)["kind"] != "Test" || b.bytes != 0 {
		t.Fatal(value, err, src, b.bytes)
	}
}
