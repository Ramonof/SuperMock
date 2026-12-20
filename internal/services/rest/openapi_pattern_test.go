package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

const patternContract = `openapi: 3.0.3
paths:
  /articles/{sku}:
    get:
      parameters:
        - {in: path, name: sku, required: true, schema: {type: string, pattern: '^[A-Z]{2}-[0-9]{6}$'}}
        - {in: query, name: batch, required: true, schema: {type: string, pattern: '^B[0-9]+$', minLength: 19, maxLength: 19}}
      responses:
        '200':
          content:
            application/json:
              schema:
                type: object
                properties:
                  email: {type: string, pattern: '^client-[0-9]{4}$'}
                  codes: {type: array, minItems: 5, uniqueItems: true, items: {type: string, pattern: '^(FR|IT)-[0-9]{5}$'}}
                  explicit: {type: string, pattern: '^X-[0-9]$', example: X-1}
`

func TestOpenAPIPatternExamplesServeGeneratedRoute(t *testing.T) {
	store, status := importExampleDocumentWithQuery(t, patternContract, "?generateParameters=true")
	if status != 200 || len(store.saved) != 1 {
		t.Fatal(status)
	}
	stub := store.saved[0]
	var params map[string]string
	if !regexp.MustCompile(`^/articles/[A-Z]{2}-[0-9]{6}$`).MatchString(stub.Path) || json.Unmarshal([]byte(stub.QueryParams), &params) != nil || !regexp.MustCompile(`^B[0-9]{18}$`).MatchString(params["batch"]) {
		t.Fatal(stub.Path, params)
	}
	store.stubs = store.saved
	w := httptest.NewRecorder()
	newTestService(store).ServeStub(w, httptest.NewRequest("GET", "/projects/1"+stub.Path+"?batch="+params["batch"], nil))
	var body struct {
		Email, Explicit string
		Codes           []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || !regexp.MustCompile(`^client-[0-9]{4}$`).MatchString(body.Email) || body.Explicit != "X-1" || len(body.Codes) != 5 {
		t.Fatal(w.Code, w.Body.String())
	}
	seen := map[string]bool{}
	for _, s := range body.Codes {
		if seen[s] || !regexp.MustCompile(`^(FR|IT)-[0-9]{5}$`).MatchString(s) {
			t.Fatal(body.Codes)
		}
		seen[s] = true
	}
}

func TestOpenAPIPatternErrorsAreAtomic(t *testing.T) {
	for _, constraint := range []string{
		"pattern: '^ABC$', minLength: 12", "pattern: '^A{10}$', maxLength: 4", "pattern: '['",
		"pattern: 'a^b'", "pattern: '^((((a*)*)*)*)*X$'", "pattern: '^XYZ$', x-faker: id.uuid",
	} {
		store, code := importExampleDocument(t, strings.Replace(patternContract, "pattern: '^client-[0-9]{4}$'", constraint, 1))
		if code != 400 || store.batchCalls != 0 {
			t.Fatalf("%s: status %d", constraint, code)
		}
	}
	b := sampleBudget{nodes: 4, bytes: 12}
	s := openapi3.NewStringSchema().WithPattern("^Ж{4}$")
	if _, err := b.generate(s, ""); err != nil || b.bytes != 4 {
		t.Fatal(err, b.bytes)
	}
	if _, err := b.generate(s, ""); err != errSampleLimit {
		t.Fatal(err)
	}
}
