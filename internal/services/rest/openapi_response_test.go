package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

const inventoryResponses = `openapi: 3.0.3
info: {title: Inventory, version: "1"}
paths:
  /inventory:
    get:
      responses: &outputs
        '2XX':
          description: Inventory
          headers: {X-Stock: {required: true, schema: {type: integer}}}
          content: {application/json: {schema: {type: object, required: [stock], properties: {stock: {type: integer}}}}}
        '307': {description: Redirect, headers: {Location: {required: true, schema: {type: string}}}}
    head:
      responses: *outputs
`

func TestRenderedOpenAPIResponse(t *testing.T) {
	const jsonHeaders = `{"Content-Type":"application/json","X-Stock":"3","X-Stub":"inventory"}`
	for _, tc := range []struct {
		name, method, headers, body string
		status, want                int
	}{
		{"range", "GET", jsonHeaders, `{"stock":3}`, 201, 201},
		{"schema", "GET", jsonHeaders, `{"stock":"3"}`, 201, 500},
		{"trailing data", "GET", jsonHeaders, `{"stock":3} {}`, 200, 500},
		{"missing header", "GET", `{"Content-Type":"application/json"}`, `{"stock":3}`, 200, 500},
		{"wrong media type", "GET", `{"X-Stock":"3","X-Stub":"inventory"}`, `{"stock":3}`, 200, 500},
		{"unknown status", "GET", jsonHeaders, `{"stock":3}`, 418, 500},
		{"head skips body", "HEAD", jsonHeaders, "", 200, 200},
		{"head checks headers", "HEAD", "{}", "", 200, 500},
		{"redirect checks headers", "GET", "{}", "", 307, 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &widgetStore{doc: inventoryResponses, revision: 1, validateResponses: true}
			store.stubs = []models.RestStub{{ID: 7, Method: tc.method, Path: "/inventory", Type: "text", ResponseStatus: tc.status,
				ResponseBody: tc.body, ResponseHeaders: tc.headers, ChunkedDelay: &models.ChunkedDelay{NumberOfChunks: 2, TotalDuration: 2}}}
			service := New(nil, store, store, store, store)
			w := httptest.NewRecorder()
			w.Header().Set("Access-Control-Allow-Origin", "*")
			service.ServeStub(w, httptest.NewRequest(tc.method, "/projects/1/inventory", nil))
			if w.Code != tc.want || w.Header().Get("Access-Control-Allow-Origin") != "*" {
				t.Fatal(w.Code, w.Body.String(), w.Header())
			}
			if tc.want == 500 && (!strings.Contains(w.Body.String(), `"code":103`) || w.Header().Get("X-Stub") != "" || w.Flushed) {
				t.Fatal("partial stub response", w.Body.String(), w.Header(), w.Flushed)
			}
			if tc.method == "GET" && tc.want == 201 && (!w.Flushed || w.Body.String() != tc.body) {
				t.Fatal("invalid chunk delivery", w.Body.String())
			}
			if last := store.logs[len(store.logs)-1]; last.Status != tc.want || !last.Matched {
				t.Fatal(last)
			} else if tc.name == "schema" {
				want := models.ValidationIssue{HTTPMessage: "response", Within: "body", Rule: "type", Field: "/stock"}
				if len(last.ValidationIssues) != 1 || last.ValidationIssues[0] != want {
					t.Fatal(last.ValidationIssues)
				}
			} else if tc.name == "unknown status" {
				if len(last.ValidationIssues) != 1 || last.ValidationIssues[0].Within != "status" {
					t.Fatal(last.ValidationIssues)
				}
			} else if tc.name == "wrong media type" {
				if len(last.ValidationIssues) != 1 || last.ValidationIssues[0].Field != "Content-Type" {
					t.Fatal(last.ValidationIssues)
				}
			}
		})
	}
}
