package rest

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

const referencedExamples = `openapi: 3.0.3
paths:
  /a:
    get:
      responses:
        '201': {$ref: '#/components/responses/Created'}
  /b:
    get:
      responses:
        '202':
          content:
            text/plain:
              examples:
                z: {value: second}
                a: {value: first}
components:
  responses:
    Created: {$ref: '#/components/responses/Result'}
    Result:
      content:
        application/json:
          examples:
            success: {$ref: '#/components/examples/Item'}
  examples:
    Item: {$ref: '#/components/examples/Value'}
    Value: {value: {serial: "001"}}
`

func importExampleDocument(t *testing.T, source string) (*testStore, int) {
	return importExampleDocumentWithQuery(t, source, "")
}

func importExampleDocumentWithQuery(t *testing.T, source, query string) (*testStore, int) {
	t.Helper()
	store := &testStore{}
	w := httptest.NewRecorder()
	r := mux.SetURLVars(httptest.NewRequest("POST", "/"+query, strings.NewReader(source)), map[string]string{"project_id": "1"})
	newTestService(store).ImportOpenAPI(w, r)
	return store, w.Code
}

func TestImportOpenAPIReferencedExamples(t *testing.T) {
	store, status := importExampleDocument(t, referencedExamples)
	if status != 200 || len(store.saved) != 2 {
		t.Fatal(status, store.saved)
	}
	a, b := store.saved[0], store.saved[1]
	var item map[string]string
	if json.Unmarshal([]byte(a.ResponseBody), &item) != nil || item["serial"] != "001" || a.ResponseStatus != 201 {
		t.Fatal(a)
	}
	if b.Type != "text" || b.ResponseBody != "first" || b.ResponseStatus != 202 {
		t.Fatal(b)
	}
	for _, value := range []string{"null", "false", "0", "9007199254740993"} {
		src := `{"openapi":"3.0.3","paths":{"/a":{"get":{"responses":{"200":{"content":{"application/json":{"examples":{"demo":{"value":` + value + `}}}}}}}}}}`
		result, status := importExampleDocument(t, src)
		if status != 200 || len(result.saved) != 1 || result.saved[0].ResponseBody != value {
			t.Fatal(value, status, result.saved)
		}
	}
}

func TestImportOpenAPIBadReferenceIsAtomic(t *testing.T) {
	for _, change := range [][2]string{
		{"#/components/responses/Result", "#/components/responses/Created"},
		{"#/components/examples/Value", "#/components/examples/Missing"},
		{"#/components/examples/Value", "examples.yaml#/Value"},
		{"a: {value: first}", "a: {externalValue: example.txt}"},
	} {
		store, status := importExampleDocument(t, strings.Replace(referencedExamples, change[0], change[1], 1))
		if status != 400 || store.batchCalls != 0 {
			t.Fatal(change, status, store.saved)
		}
	}
}

func TestOpenAPIExpandedExampleLimitIsAtomic(t *testing.T) {
	paths := map[string]any{}
	for i := 0; i < 33; i++ {
		paths[fmt.Sprintf("/item%d", i)] = json.RawMessage(`{"get":{"responses":{"200":{"$ref":"#/components/responses/Item"}}}}`)
	}
	doc, err := json.Marshal(map[string]any{"openapi": "3.0.3", "paths": paths, "components": map[string]any{
		"responses": map[string]any{"Item": map[string]any{"content": map[string]any{"text/plain": map[string]any{"example": strings.Repeat("x", 1<<20)}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	store, status := importExampleDocument(t, string(doc))
	if status != 413 || store.batchCalls != 0 {
		t.Fatal(status, store.batchCalls)
	}
}

func TestImportOpenAPIUnquotedYAMLResponseCodes(t *testing.T) {
	spec := strings.ReplaceAll(strings.ReplaceAll(referencedExamples, "'201':", "201:"), "'202':", "202:")
	store, status := importExampleDocument(t, spec)
	if status != 200 || len(store.saved) != 2 || store.saved[0].ResponseStatus != 201 || store.saved[1].ResponseStatus != 202 || store.saved[0].ResponseBody != `{"serial":"001"}` {
		t.Fatal(status, store.saved)
	}
	duplicate := strings.Replace(spec, "201: {$ref", "'201': {}\n        201: {$ref", 1)
	store, status = importExampleDocument(t, duplicate)
	if status != 400 || store.batchCalls != 0 {
		t.Fatalf("ambiguous response keys: %d %+v", status, store.saved)
	}
}
