package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

const specErrorContract = `openapi: 3.0.3
info: {title: Inventory, version: '1'}
paths:
  /items:
    post:
      parameters:
        - {in: query, name: ref, required: true, schema: {type: integer}}
        - {in: header, name: X-Token, required: true, schema: {type: string}}
      requestBody:
        content:
          application/json:
            schema: {type: object}
      responses:
        '201': {description: Created}
        '422': {$ref: '#/components/responses/Invalid'}
        '4XX': {description: Other, content: {text/plain: {example: range}}}
        '5XX':
          description: Failed
          content:
            application/json:
              schema: {type: object, required: [reason], properties: {reason: {type: string, enum: [failure]}}}
components:
  responses:
    Invalid:
      description: Invalid request
      content:
        text/plain:
          example: '{{message}} {{request.method}} {{request.path}} {{response.status}} {{#each errors}}<{{{this}}}>{{/each}}'
        application/problem+json:
          examples:
            primary:
              value: {reason: '{{message}}', details: '{{errors}}', value: '{{request.query.input}}', key: '{{jsonPath request.body "$.item"}}'}
`

func TestSpecErrorNegotiation(t *testing.T) {
	names := []string{"text/plain", "application/problem+json"}
	for _, tc := range []struct{ accept, want string }{
		{"", names[0]}, {"*/*", names[0]}, {"text/*;q=0, */*;q=1", names[1]},
		{"application/*;q=.7, text/plain;q=.2", names[1]}, {"image/png", ""},
		{"text/plain;q=0, */*;q=0", ""}, {"*/*;q=NaN", ""},
	} {
		if got := models.SelectPreferredMedia(names, tc.accept); got != tc.want {
			t.Errorf("%q = %q, want %q", tc.accept, got, tc.want)
		}
	}
	quoted := `text/plain;profile="a,b"`
	if got := models.SelectPreferredMedia([]string{names[1], quoted}, quoted+", */*;q=.1"); got != quoted {
		t.Fatal(got)
	}
}

func TestSpecErrorThroughStub(t *testing.T) {
	store := &widgetStore{doc: specErrorContract, revision: 1, mode: "hard-spec", validateResponses: true}
	store.stubs = []models.RestStub{{ID: 2, Path: "/items", Method: "POST", Type: "text", ResponseStatus: 200, ResponseBody: "invalid", ResponseHeaders: `{"X-Stub":"must not leak"}`}}
	service := New(nil, store, store, store, store)
	call := func(path, accept string, valid bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/projects/1"+path, strings.NewReader(`{"item":"A"}`))
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		req.Header.Set("Content-Type", "application/json")
		if valid {
			req.Header.Set("X-Token", "ok")
		}
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		return w
	}
	w := call("/items", "", false)
	if w.Code != 422 || w.Header().Get("Content-Type") != "text/plain" || !strings.Contains(w.Body.String(), "Request failed OpenAPI validation POST /items 422") || !strings.Contains(w.Body.String(), "ref") || !strings.Contains(w.Body.String(), "X-Token") {
		t.Fatal(w.Code, w.Header(), w.Body.String())
	}
	if len(store.logs) != 1 || store.logs[0].Status != 422 || store.logs[0].Matched || len(store.logs[0].ValidationIssues) != 2 {
		t.Fatal(store.logs)
	}
	w = call("/items?input=%22%3C%26", "application/*", false)
	var result struct {
		Reason, Value, Key string
		Details            []string
	}
	if w.Code != 422 || w.Header().Get("Content-Type") != "application/problem+json" || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Reason != "Request failed OpenAPI validation" || result.Value != "\"<&" || result.Key != "A" || len(result.Details) != 2 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = call("/items?ref=1", "", true)
	if w.Code != 500 || w.Body.String() != `{"reason":"failure"}` || w.Header().Get("X-Stub") != "" || !store.logs[len(store.logs)-1].Matched {
		t.Fatal(w.Code, w.Body.String(), w.Header(), store.logs)
	}
	for _, change := range []struct {
		doc, accept, path, want string
		code                    int
	}{
		{strings.Replace(specErrorContract, "'422':", "'400':", 1), "", "/items", "POST /items 400", 400},
		{strings.Replace(specErrorContract, "'422':", "'404':", 1), "", "/items", "range", 400},
		{strings.ReplaceAll(strings.Replace(specErrorContract, "'422':", "'404':", 1), "'4XX':", "default:"), "", "/items", "range", 400},
		{specErrorContract, "image/png", "/items", `"code":103`, 422},
		{strings.Replace(specErrorContract, "{{message}}", "{{unknown}}", 1), "", "/items", `"code":103`, 422},
		{specErrorContract, "", "/unknown", `"code":103`, 400},
	} {
		store.doc = change.doc
		store.revision++
		w = call(change.path, change.accept, false)
		if w.Code != change.code || !strings.Contains(w.Body.String(), change.want) {
			t.Fatal(w.Code, w.Body.String(), change)
		}
	}
}
