package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

const parameterizedExamples = `openapi: 3.0.3
paths:
  /catalog/{id}:
    parameters:
      - {$ref: '#/components/parameters/Id'}
      - {name: view, in: query}
    get:
      operationId: item
      parameters:
        - {name: view, in: query, required: true}
        - {name: extra, in: query}
      responses:
        '200':
          content:
            text/plain:
              examples:
                full: {$ref: '#/components/examples/Details'}
                count:
                  x-parameter-values: {id: 9007199254740993, view: true}
                  value: count
                summary:
                  x-parameter-values: {id: 'x y', view: short}
                  value: short
components:
  parameters:
    Id: {name: id, in: path, required: true}
  examples:
    Details:
      x-parameter-values: {id: 'x y', view: complete, extra: ignored}
      value: details
`

func TestImportParametersRouteToTheirExamples(t *testing.T) {
	store, status := importExampleDocument(t, parameterizedExamples)
	if status != 200 || len(store.saved) != 3 {
		t.Fatal(status, store.saved)
	}
	store.stubs = store.saved
	for _, tc := range []struct {
		path, body string
		code       int
	}{
		{"/catalog/x%20y?view=short", "short", 200},
		{"/catalog/x%20y?extra=anything&view=complete", "details", 200},
		{"/catalog/9007199254740993?view=true", "count", 200},
		{"/catalog/x%20y", "", 404},
	} {
		w := httptest.NewRecorder()
		newTestService(store).ServeStub(w, httptest.NewRequest("GET", "/projects/1"+tc.path, nil))
		if w.Code != tc.code || (tc.code == 200 && w.Body.String() != tc.body) {
			t.Fatal(tc.path, w.Code, w.Body.String())
		}
	}
}

func TestBadParameterizedExamplesRejectWholeImport(t *testing.T) {
	for _, change := range [][2]string{
		{"view: short", "view: complete"},
		{"view: short", "unknown: short"},
		{"view: short", "view: [[short]]"},
		{"#/components/parameters/Id", "#/components/parameters/Missing"},
		{"id: 'x y', view: short", "id: [['nested']], view: short"},
	} {
		store, status := importExampleDocument(t, strings.Replace(parameterizedExamples, change[0], change[1], 1))
		if status != 400 || store.batchCalls != 0 {
			t.Fatal(change, status, store.saved)
		}
	}
}
