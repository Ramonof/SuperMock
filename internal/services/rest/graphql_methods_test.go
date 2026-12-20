package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/graphql"
)

func TestGraphQLBodyMethods(t *testing.T) {
	const body = `{"query":"query Chosen($id:ID!){item(id:$id)}","variables":{"id":"A"}}`
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "QUERY", "OPTIONS", "HEAD", "TRACE"} {
		t.Run(method, func(t *testing.T) {
			store := &subgraphStore{current: models.GraphQLRuntime{Revision: 1, Document: `type Query {item(id:ID!):String!}`, Generation: `{"string":{"fixed":"answer"}}`, Validation: "hard", Recording: true}}
			service := New(nil, store, store, store, store)
			call := func(method, body string) *httptest.ResponseRecorder {
				r := httptest.NewRequest(method, "/projects/1/graphql?query=%7Bwrong%7D", strings.NewReader(body))
				w := httptest.NewRecorder()
				service.ServeStub(w, r)
				return w
			}
			w := call(method, body)
			if w.Code != 200 || w.Body.String() != `{"data":{"item":"answer"}}` {
				t.Fatal(w.Code, w.Body)
			}
			if len(store.logs) != 1 || store.logs[0].GraphQLCapture == nil {
				t.Fatalf("missing %s capture", method)
			}
			entry := store.logs[0]
			stub, err := recordedGraphQLStub(entry, entry.GraphQLCapture)
			if err != nil || stub.Method != method || stub.ResponseBody != w.Body.String() {
				t.Fatal(stub, err)
			}
			if !stub.RequestConditions.GraphQLQuery.Matches(graphql.ReadRequest(httptest.NewRequest(method, "/", nil), []byte(body))) {
				t.Fatal("wrong operation")
			}
			stub.ResponseStatus = 201
			store.stubs = []models.RestStub{stub}
			if replay := call(method, body); replay.Code != 201 {
				t.Fatal(replay.Code, replay.Body)
			}
			if invalid := call(method, `{"query":"{wrong}"}`); invalid.Code != 400 {
				t.Fatal(invalid.Code, invalid.Body)
			}
		})
	}
}

func TestGraphQLBodyMethodLimits(t *testing.T) {
	store := &subgraphStore{current: models.GraphQLRuntime{Revision: 1, Document: `type Query {item:String} type Mutation{save:Boolean!}`, Generation: `{"boolean":true}`, Validation: "off"}}
	service := New(nil, store, store, store, store)
	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{"PUT", "/", `{"query":"mutation{save}"}`, 200}, {"PATCH", "/graphql", "bad", 400},
		{"QUERY", "/graphql", strings.Repeat(" ", (1<<20)+1), 413},
		{"GET", "/graphql?query=mutation%7Bsave%7D", "", 405},
		{"GET", "/graphql?query=%7Bitem%7D", "ignored", 200},
	} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest(tc.method, "/projects/1"+tc.path, strings.NewReader(tc.body)))
		if w.Code != tc.want {
			t.Errorf("%s %s: %d %s", tc.method, tc.path, w.Code, w.Body)
		}
	}
}
