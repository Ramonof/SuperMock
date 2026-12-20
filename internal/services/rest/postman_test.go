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

func TestPostmanRepeatedResponseFields(t *testing.T) {
	const archive = `{"info":{"schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"login","request":{"method":"GET","url":"/session"},"response":[{"code":200,"body":"first","header":[{"key":"Set-Cookie","value":"a=1"},{"key":"set-cookie","value":"ignore","disabled":true},{"key":"set-cookie","value":"b=2"},{"key":"Content-Length","value":"10"}]},{"code":202,"header":[{"key":"X-Tag","value":"a"},{"key":"X-Tag","value":"a"}]}]}]}`
	store := &testStore{}
	w := httptest.NewRecorder()
	svc := newTestService(store)
	vars := map[string]string{"project_id": "1"}
	svc.ImportPostman(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(archive)), vars))
	if w.Code != 200 || len(store.saved) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	store.stubs = store.saved
	for _, tc := range []struct {
		key, want string
		status    int
	}{
		{"Set-Cookie", "a=1|b=2", 200}, {"X-Tag", "a|a", 202}, {"Set-Cookie", "a=1|b=2", 200},
	} {
		w = httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("GET", "/projects/1/session", nil))
		if w.Code != tc.status || strings.Join(w.Header().Values(tc.key), "|") != tc.want || w.Header().Get("Content-Length") == "10" {
			t.Fatal(w.Code, w.Header(), w.Body.String())
		}
	}
	mappings, err := ReadImportFile([]byte(archive))
	if err != nil || len(mappings) != 2 || strings.Join(mappings[0].Response.Headers["Set-Cookie"], "|") != "a=1|b=2" || len(mappings[1].Response.Headers["X-Tag"]) != 2 {
		t.Fatal(mappings, err)
	}
	for _, bad := range []string{strings.ReplaceAll(archive, "X-Tag", "Content-Type"), strings.Replace(archive, `"b=2"`, `"b=\r\nbad"`, 1)} {
		dst := &testStore{}
		w := httptest.NewRecorder()
		newTestService(dst).ImportPostman(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(bad)), vars))
		if w.Code != 400 || dst.batchCalls != 0 {
			t.Fatal(w.Code, dst.batchCalls)
		}
	}
}
