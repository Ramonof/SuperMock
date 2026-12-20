package rest

import (
	"fmt"
	"testing"
)

func TestOpenAPIDecimalGridBoundaries(t *testing.T) {
	for _, tc := range []struct{ kind, bounds, want string }{
		{"number", "minimum: 0.3, maximum: 0.3, multipleOf: 0.1", "0.3"},
		{"number", "minimum: -0.3, maximum: -0.3, multipleOf: 0.1", "-0.3"},
		{"number", "minimum: 1.15, maximum: 1.15, multipleOf: 0.01", "1.15"},
		{"number", "minimum: 0.2, exclusiveMinimum: true, maximum: 0.4, exclusiveMaximum: true, multipleOf: 0.1", "0.3"},
		{"number", "minimum: -0.4, exclusiveMinimum: true, maximum: -0.2, exclusiveMaximum: true, multipleOf: 0.1", "-0.3"},
		{"number", "minimum: 0.3, exclusiveMinimum: true, maximum: 0.4, exclusiveMaximum: true, multipleOf: 0.1", ""},
		{"integer", "minimum: 6, maximum: 8, multipleOf: 0.35", "7"},
		{"integer", "minimum: 1, maximum: 2, multipleOf: 1.5", ""},
	} {
		doc := fmt.Sprintf(`openapi: 3.0.3
paths:
  /values:
    get:
      responses:
        '200':
          content:
            application/json:
              schema: {type: %s, %s}
`, tc.kind, tc.bounds)
		store, status := importExampleDocument(t, doc)
		if tc.want == "" {
			if status != 400 || store.batchCalls != 0 {
				t.Errorf("%s: accepted impossible interval", tc.bounds)
			}
			continue
		}
		if status != 200 || len(store.saved) != 1 || store.saved[0].ResponseBody != tc.want {
			t.Errorf("%s: expected %s, status %d, saved %v", tc.bounds, tc.want, status, store.saved)
		}
	}
}
