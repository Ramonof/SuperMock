package app

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/gorilla/mux"
)

type apiOperation struct {
	Path   string `json:"path"`
	Method string `json:"method"`
}

var routeChoices = regexp.MustCompile(`\{[a-z_]+:([a-z0-9_|-]+)\}`)

// Show each concrete alias instead of asking users to understand mux patterns.
func operationPaths(path string) []string {
	m := routeChoices.FindStringSubmatch(path)
	if m == nil {
		return []string{path}
	}
	var result []string
	for _, choice := range strings.Split(m[1], "|") {
		result = append(result, operationPaths(strings.Replace(path, m[0], choice, 1))...)
	}
	return result
}

// Capture only management routes after registration. Requests from the UI
// still go through the original handlers and their resource-specific guards.
func registerOperationCatalog(api *mux.Router) {
	var operations []apiOperation
	seen := make(map[apiOperation]bool)
	err := api.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
		path, err := route.GetPathTemplate()
		if err != nil || !strings.HasPrefix(path, "/api/v1/") {
			return nil
		}
		methods, err := route.GetMethods()
		if err != nil {
			return nil
		}
		for _, path := range operationPaths(path) {
			for _, method := range methods {
				op := apiOperation{strings.TrimPrefix(path, "/api/v1"), method}
				if method != http.MethodOptions && !seen[op] {
					seen[op] = true
					operations = append(operations, op)
				}
			}
		}
		return nil
	})
	if err != nil {
		panic(err)
	}
	slices.SortFunc(operations, func(a, b apiOperation) int {
		if a.Path == b.Path {
			return strings.Compare(a.Method, b.Method)
		}
		return strings.Compare(a.Path, b.Path)
	})
	api.HandleFunc("/operations", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-store")
		_ = json.NewEncoder(w).Encode(operations)
	}).Methods("GET", "OPTIONS")
}
