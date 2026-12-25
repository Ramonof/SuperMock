package rest

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

const widgetContract = `openapi: 3.0.3
info: {title: Inventory, version: "1"}
servers: [{url: "https://catalog.example.test/api"}]
paths:
  /widgets/{id}:
    parameters:
      - {in: path, name: id, required: true, schema: {type: integer}}
    post:
      parameters:
        - {in: query, name: limit, required: true, schema: {type: integer, minimum: 1}}
        - {in: header, name: X-Client, required: true, schema: {type: string}}
      requestBody:
        required: true
        content:
          application/json:
            schema: {$ref: '#/components/schemas/Widget'}
      responses:
        '201': {description: Created}
components:
  schemas:
    Widget:
      type: object
      required: [name]
      properties:
        name: {type: string}
`

type widgetStore struct {
	testStore
	revision          int64
	doc               string
	fullReads         int
	validateResponses bool
	mode              string
}

func (s *widgetStore) OpenAPIContract(_ context.Context, project int, known int64) (models.OpenAPIContract, error) {
	if project != 1 || s.doc == "" {
		return models.OpenAPIContract{}, sql.ErrNoRows
	}
	contract := models.OpenAPIContract{Revision: s.revision, ValidateResponses: s.validateResponses, Mode: s.mode}
	if known != s.revision && known != -1 {
		contract.Document = s.doc
		s.fullReads++
	}
	return contract, nil
}
func (s *widgetStore) PutOpenAPIContract(_ context.Context, _ int, doc models.OpenAPIContract, revision *int64, generation models.OpenAPIStubGeneration) error {
	if revision != nil && (*revision == 0 && s.doc != "" || *revision != 0 && (s.doc == "" || *revision != s.revision)) {
		return storage.ErrConflict
	}
	s.doc = doc.Document
	s.validateResponses = doc.ValidateResponses
	s.mode = doc.Mode
	s.revision++
	return nil
}
func (s *widgetStore) DeleteOpenAPIContract(_ context.Context, _ int, revision *int64) error {
	if revision != nil && (s.doc == "" || *revision != s.revision) {
		return storage.ErrConflict
	}
	s.doc = ""
	return nil
}

func TestProjectRequestContract(t *testing.T) {
	store := &widgetStore{doc: widgetContract, revision: 1}
	store.stubs = []models.RestStub{{ID: 1, Path: "/widgets/{id}", Method: "POST", Type: "template", ResponseStatus: 201, ResponseBody: "{{{request.body}}}"}}
	service := New(nil, store, store, store, store)
	const valid = `{"name":"M5"}`
	for _, tc := range []struct {
		label, method, target, body, header string
		status                              int
	}{
		{"valid", "POST", "1/widgets/7?limit=1", valid, "client", 201},
		{"path type", "POST", "1/widgets/abc?limit=1", valid, "client", 400},
		{"query minimum", "POST", "1/widgets/7?limit=0", valid, "client", 400},
		{"required header", "POST", "1/widgets/7?limit=1", valid, "", 400},
		{"required body", "POST", "1/widgets/7?limit=1", "", "client", 400},
		{"local schema reference", "POST", "1/widgets/7?limit=1", "{}", "client", 400},
		{"invalid JSON", "POST", "1/widgets/7?limit=1", valid + " {}", "client", 400},
		{"body limit", "POST", "1/widgets/7?limit=1", strings.Repeat("x", 1<<20+1), "client", 413},
		{"method", "GET", "1/widgets/7?limit=1", valid, "client", 400},
		{"unknown path", "POST", "1/missing?limit=1", valid, "client", 400},
		{"independent project", "POST", "17/widgets/abc", "{}", "", 201},
	} {
		t.Run(tc.label, func(t *testing.T) {
			r := httptest.NewRequest(tc.method, "/projects/"+tc.target, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			if tc.header != "" {
				r.Header.Set("X-Client", tc.header)
			}
			w := httptest.NewRecorder()
			service.ServeStub(w, r)
			last := store.logs[len(store.logs)-1]
			if tc.status >= 400 && (len(last.ValidationIssues) != 1 || last.ValidationIssues[0].HTTPMessage != "request") {
				t.Fatal("missing contract issue", last)
			}
			if tc.label == "required header" {
				want := models.ValidationIssue{HTTPMessage: "request", Within: "header", Rule: "required", Field: "X-Client"}
				if last.ValidationIssues[0] != want {
					t.Fatal(last.ValidationIssues)
				}
			}
			if tc.status == 201 && len(last.ValidationIssues) != 0 {
				t.Fatal(last.ValidationIssues)
			}
			if w.Code != tc.status || last.Status != tc.status || last.Matched != (tc.status == 201) {
				t.Fatalf("response %d %s, journal %+v", w.Code, w.Body.String(), last)
			}
			if tc.status == 201 && w.Body.String() != tc.body {
				t.Fatal("template lost original body", w.Body.String())
			}
			if tc.status == 400 && !strings.Contains(w.Body.String(), `"code":103`) {
				t.Fatal(w.Body.String())
			}
		})
	}
	if store.fullReads != 1 {
		t.Fatal("document fetched", store.fullReads, "times")
	}
}

func TestProjectContractRejectsUnsupportedDocuments(t *testing.T) {
	for _, document := range []string{"{}", strings.Replace(widgetContract, "3.0.3", "3.2.0", 1), strings.Replace(widgetContract, "3.0.3", "3.1.bad", 1),
		strings.Replace(widgetContract, "#/components/schemas/Widget", "./widget.yaml", 1),
		strings.Replace(widgetContract, "#/components/schemas/Widget", "#/components/schemas/Missing", 1)} {
		if _, err := compileContract(context.Background(), document, false); err == nil {
			t.Fatal("unexpectedly accepted", document)
		}
	}
}

func TestProjectContractPaused(t *testing.T) {
	store := &widgetStore{doc: widgetContract, revision: 1, mode: "hard", validateResponses: true}
	store.stubs = []models.RestStub{{ID: 1, Path: "/widgets/{id}", Method: "POST", Type: "text", ResponseStatus: 201, ResponseBody: "created"}}
	service := New(nil, store, store, store, store)
	for _, mode := range []string{"hard", "none", "none", "hard"} {
		if store.mode != mode {
			store.revision++
		}
		store.mode = mode
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("POST", "/projects/1/widgets/bad", nil))
		log := store.logs[len(store.logs)-1]
		if mode == "none" {
			if w.Code != 201 || w.Body.String() != "created" || len(log.ValidationIssues) != 0 || store.fullReads != 2 {
				t.Fatal(w.Code, log)
			}
		} else if w.Code != 400 || len(log.ValidationIssues) == 0 {
			t.Fatal(w.Code, log)
		}
	}
}

func TestProjectContractOpenAPI31(t *testing.T) {
	const doc = `openapi: 3.1.0
info: {title: Orders, version: "1"}
paths:
  /orders:
    post:
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              required: [kind, amount, memo]
              properties:
                kind: {const: order}
                amount: {type: integer, exclusiveMinimum: 10}
                memo: {type: [string, "null"]}
      responses:
        "200":
          description: created
          content:
            application/json:
              schema: {const: done}
`
	const valid = `{"kind":"order","amount":11,"memo":null}`
	for _, tc := range []struct {
		input, output string
		want          int
	}{
		{valid, `"done"`, 200},
		{strings.Replace(valid, "null", `"text"`, 1), `"done"`, 200},
		{strings.Replace(valid, "null", "true", 1), `"done"`, 400},
		{strings.Replace(valid, "order", "test", 1), `"done"`, 400},
		{strings.Replace(valid, "11", "10", 1), `"done"`, 400},
		{valid, `"pending"`, 500},
	} {
		store := &widgetStore{doc: doc, revision: 1, validateResponses: true}
		store.stubs = []models.RestStub{{ID: 7, Method: "POST", Path: "/orders", Type: "text", ResponseStatus: 200, ResponseHeaders: `{"Content-Type":"application/json"}`, ResponseBody: tc.output}}
		req := httptest.NewRequest("POST", "/projects/1/orders", strings.NewReader(tc.input))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		New(nil, store, store, store, store).ServeStub(w, req)
		if w.Code != tc.want {
			t.Errorf("%s -> %s: expected %d, got %d %s", tc.input, tc.output, tc.want, w.Code, w.Body.String())
		}
	}
}
