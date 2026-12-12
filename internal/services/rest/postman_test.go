package rest

import (
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestImportPostmanExamples(t *testing.T) {
	const payload = `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"variable":[{"key":"view","value":"short"}],"item":[{"name":"Users","item":[{"name":"Lookup","request":{"method":"GET","url":{"raw":"{{baseUrl}}/users/:id","query":[{"key":"view","value":"{{view}}"},{"key":"skip","value":"y","disabled":true}]}},"response":[{"code":200,"body":"ready","header":[{"key":"Content-Type","value":"text/plain"}]},{"code":404,"body":""},{"originalRequest":{"method":"GET","url":"https://example.test/other"},"code":204}]}]}]}`
	store := &testStore{}
	w := httptest.NewRecorder()
	svc := newTestService(store)
	svc.ImportPostman(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(payload)), map[string]string{"project_id": "7"}))
	if w.Code != 200 || store.batchCalls != 1 || len(store.saved) != 2 {
		t.Fatal(w.Code, w.Body.String(), store.saved)
	}
	s := store.saved[0]
	if s.Name != "Users/Lookup" || s.Path != "/users/{id}" || s.QueryParams != `{"view":"short"}` || s.ProjectId != 7 {
		t.Fatal(s)
	}
	steps, err := models.ParseResponseSteps(s.ResponseSequence)
	if err != nil || len(steps) != 2 {
		t.Fatal(err, steps)
	}
	got := steps[1].Apply(s)
	if got.ResponseStatus != 404 || got.ResponseBody != "" {
		t.Fatal(got)
	}
	if store.saved[1].Path != "/other" || store.saved[1].ResponseStatus != 204 {
		t.Fatal(store.saved[1])
	}
}
func TestPostmanRejectedCollectionIsAtomic(t *testing.T) {
	const prefix = `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.0.0/collection.json"},"item":[{"name":"one","request":"https://example.test/one"},`
	for _, item := range []string{`{"name":"bad","request":{"method":"GET","url":"/{{unknown}}/two"}}`, `{"name":"duplicate","request":"https://example.test/one"}`} {
		store := &testStore{}
		w := httptest.NewRecorder()
		newTestService(store).ImportPostman(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(prefix+item+"]}")), map[string]string{"project_id": "9"}))
		if w.Code != 400 || store.batchCalls != 0 {
			t.Fatal(w.Code, store.batchCalls)
		}
	}
}
func TestPostmanStructuredPath(t *testing.T) {
	for _, raw := range []string{`{"path":"api/:id"}`, `{"path":["api",{"value":":id"}]}`} {
		path, _, err := collectionRoute(collectionRequest{URL: []byte(raw)}, nil)
		if err != nil || path != "/api/{id}" {
			t.Fatal(path, err)
		}
	}
}
