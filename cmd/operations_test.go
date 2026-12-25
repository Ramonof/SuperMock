package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gorilla/mux"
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
		checkWikiCatalog(t, seen)
		t.Logf("%d authenticated API operations", len(rows))
	}
}

func checkWikiCatalog(t *testing.T, registered map[apiOperation]bool) {
	t.Helper()
	data, err := os.ReadFile("../docs/wiki/api-index.md")
	if err != nil {
		t.Fatal(err)
	}
	indexed := map[apiOperation]bool{}
	for i, line := range strings.Split(string(data), "\n") {
		row := strings.Split(line, "|")
		if len(row) != 5 || !strings.HasPrefix(strings.TrimSpace(row[2]), "`/") {
			continue
		}
		if !strings.Contains(row[3], "](") {
			t.Errorf("api-index.md:%d: missing screen guide", i+1)
		}
		path := strings.Trim(strings.TrimSpace(row[2]), "`")
		for _, method := range strings.Split(row[1], ",") {
			op := apiOperation{Path: path, Method: strings.TrimSpace(method)}
			if indexed[op] || !registered[op] {
				t.Errorf("api-index.md:%d: duplicate or unknown operation %v", i+1, op)
			}
			indexed[op] = true
		}
	}
	for op := range registered {
		if !indexed[op] {
			t.Errorf("missing from api-index.md: %v", op)
		}
	}
}
