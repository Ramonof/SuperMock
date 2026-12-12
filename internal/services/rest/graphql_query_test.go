package rest

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestGraphQLQuerySelection(t *testing.T) {
	var conditions models.RequestConditions
	if err := json.Unmarshal([]byte(`{"graphqlQuery":"{ book(id:1){name id} }"}`), &conditions); err != nil {
		t.Fatal(err)
	}
	stub := models.RestStub{ID: 1, Name: "Books", Type: "text", Method: "ANY", Path: "/graphql", ResponseStatus: 201, RequestConditions: &conditions}
	fallback := models.RestStub{ID: 2, Type: "text", Method: "ANY", Path: "/graphql", ResponseStatus: 202}
	s := newTestService(&testStore{stubs: []models.RestStub{fallback, stub}})
	if conditions.Count() != 1 {
		t.Fatal("GraphQL condition missing from specificity")
	}
	for _, tc := range []struct {
		method, query, body string
		status              int
	}{
		{"POST", "", `{"query":"query($x:ID){book(id:$x){id name}}","variables":{"x":1}}`, 201},
		{"POST", "", `{"query":"{book(id:2){id name}}"}`, 202},
		{"POST", "", `{}`, 202},
		{"POST", "", strings.Repeat("x", 1<<20+1), 413},
		{"GET", "{book(id:1){id name}}", strings.Repeat("x", 1<<20+1), 201},
		{"GET", "{book(id:2){id name}}", `{"query":"{book(id:1){id name}}"}`, 202},
	} {
		r := httptest.NewRequest(tc.method, "/projects/1/graphql?query="+url.QueryEscape(tc.query), strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		s.ServeStub(w, r)
		if w.Code != tc.status {
			t.Errorf("%s %s: status %d, want %d", tc.method, tc.query, w.Code, tc.status)
		}
	}
	if _, err := mappingFromStub(stub); err == nil || !strings.Contains(err.Error(), "GraphQL") {
		t.Errorf("export error = %v", err)
	}
}
