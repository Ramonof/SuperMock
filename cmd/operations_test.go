package app

import (
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOperationCatalogUsesRegisteredRoutes(t *testing.T) {
	root := mux.NewRouter()
	root.HandleFunc("/api/v1/login", func(http.ResponseWriter, *http.Request) {}).Methods("POST")
	api := root.PathPrefix("/api/v1").Subrouter()
	api.HandleFunc("/things/{id}", func(http.ResponseWriter, *http.Request) {}).Methods("PUT", "GET", "OPTIONS")
	api.HandleFunc("/things/{id}", func(http.ResponseWriter, *http.Request) {}).Methods("GET")
	registerOperationCatalog(api)
	rec := httptest.NewRecorder()
	root.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/operations", nil))
	if strings.TrimSpace(rec.Body.String()) != `[{"path":"/things/{id}","method":"GET"},{"path":"/things/{id}","method":"PUT"}]` {
		t.Fatal(rec.Body.String())
	}
}

func checkOperationCatalog(t *testing.T, call mappingCall, admin, member string) {
	t.Helper()
	const path = "/api/v1/operations"
	call("GET", path, "", "", 401)
	for _, token := range []string{admin, member} {
		var rows []apiOperation
		if err := json.Unmarshal([]byte(call("GET", path, token, "", 200)), &rows); err != nil {
			t.Fatal(err)
		}
		seen := map[apiOperation]bool{}
		for _, op := range rows {
			if seen[op] || op.Method == "OPTIONS" || strings.Contains(op.Path, ":") || op.Path == "/login" || !strings.HasPrefix(op.Path, "/") {
				t.Fatal(op)
			}
			seen[op] = true
		}
		for _, op := range []apiOperation{{"/projects", "GET"}, {"/projects/{project_id}/stub", "POST"}, {"/mock-apis/{project_id}", "PUT"}, {"/mock-apis/{project_id}/requests", "GET"}, {"/projects/{project_id}/grpc/stub", "POST"}} {
			if !seen[op] {
				t.Errorf("missing %v", op)
			}
		}
		t.Logf("%d authenticated API operations", len(rows))
	}
}
