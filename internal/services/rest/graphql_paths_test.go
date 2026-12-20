package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGraphQLDefaultAtCustomPaths(t *testing.T) {
	for _, mode := range []string{"off", "soft", "hard"} {
		t.Run(mode, func(t *testing.T) {
			store := &subgraphStore{current: models.GraphQLRuntime{Revision: 1, Document: "type Query {name:String!} type Mutation {save:String!}", Generation: `{"string":{"fixed":"value"}}`, Validation: mode, Recording: mode != "off"}}
			service := New(nil, store, store, store, store)
			call := func(method, path, body string, want int, contains string) {
				t.Helper()
				w := httptest.NewRecorder()
				service.ServeStub(w, httptest.NewRequest(method, "/projects/1"+path, strings.NewReader(body)))
				if w.Code != want || !strings.Contains(w.Body.String(), contains) {
					t.Errorf("%s %s: got %d %s, expected %d with %s", method, path, w.Code, w.Body, want, contains)
				}
			}
			const query = `{"query":"{name}"}`
			call("GET", "/api/catalog/v3?query=%7Bname%7D", "", 200, `"name":"value"`)
			call("PATCH", "/nested/a%2Fb", query, 200, `"name":"value"`)
			if mode != "off" {
				e := store.logs[len(store.logs)-1]
				if e.GraphQLCapture == nil || e.GraphQLCapture.EscapedPath != "/nested/a%2Fb" || e.Method != "PATCH" {
					t.Fatal(e)
				}
				stub, err := recordedGraphQLStub(e, e.GraphQLCapture)
				if err != nil || stub.URLCondition() == nil || !stub.URLCondition().Accepts("/nested/a%2Fb", "/nested/a%2Fb") || stub.URLCondition().Accepts("/nested/a/b", "/nested/a/b") {
					t.Fatal(stub, err)
				}
			}
			call("POST", "/v3/data", `{"query":"{typo}"}`, 400, "errors")
			call("POST", "/v3/data", `{"query":"query One{name} query Two{name}"}`, 400, "errors")
			call("GET", "/v3/data?query=%7Bname%7D&variables=42", "", 400, "errors")
			call("GET", "/v3/data?query=mutation%7Bsave%7D", "", 405, "errors")
			call("GET", "/v3/data", "", 404, "No such stub")
			call("GET", "/v3/data?query=tea", "", 404, "No such stub")
			call("POST", "/v3/data", `{"query":"coffee"}`, 404, "No such stub")
			call("POST", "/v3/data", `{"name":"item"}`, 404, "No such stub")
			// Matching REST stubs must not be validated or recorded as GraphQL.
			store.stubs = []models.RestStub{{ID: 1, Path: "/v3/data", Method: "POST", ResponseStatus: 202, ResponseBody: "REST", Type: "text"}}
			call("POST", "/v3/data", query, 202, "REST")
			call("POST", "/v3/data", `{"query":"{typo}"}`, 202, "REST")
			if store.logs[len(store.logs)-1].GraphQLCapture != nil {
				t.Fatal("REST request recorded as GraphQL")
			}
			var conditions models.RequestConditions
			if err := json.Unmarshal([]byte(`{"bodyPatterns":[{"equalTo":"other"}]}`), &conditions); err != nil {
				t.Fatal(err)
			}
			store.stubs[0].RequestConditions = &conditions
			call("POST", "/v3/data", query, 200, `"name":"value"`)
			if err := json.Unmarshal([]byte(`{"graphqlQuery":"{alias:name}"}`), &conditions); err != nil {
				t.Fatal(err)
			}
			call("POST", "/v3/data", query, 200, `"name":"value"`)
		})
	}
}
