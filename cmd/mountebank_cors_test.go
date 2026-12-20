package app

import (
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

func checkMountebankCORS(t *testing.T, router *mux.Router, owner, id string) {
	t.Helper()
	const doc = `{"protocol":"http","allowCORS":true,"defaultResponse":{"statusCode":404},"stubs":[
		{"predicates":[{"equals":{"path":"/special","method":"OPTIONS"}}],"responses":[{"is":{"statusCode":204}},{"is":{"statusCode":202,"body":"next"}}]}
	]}`
	call := workspaceTestCall(t, router)
	path := "/api/v1/projects/" + id + "/mountebank"
	call("POST", path, "", doc, 401)
	call("POST", path, owner, doc, 200)
	for _, base := range []string{"/projects/" + id, "http://mb-cors.mock.localhost"} {
		for _, tc := range []struct {
			path string
			code int
		}{{"/special", 204}, {"/special", 202}, {"/other", 404}} {
			r := httptest.NewRequest("OPTIONS", base+tc.path, nil)
			r.Header.Set("Origin", "https://ui.example")
			r.Header.Set("Access-Control-Request-Headers", "X-A, X-B")
			r.Header.Set("Access-Control-Request-Method", "PUT")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, r)
			h := w.Header()
			if w.Code != tc.code || h.Get("Access-Control-Allow-Origin") != "https://ui.example" ||
				h.Get("Access-Control-Allow-Headers") != "X-A, X-B" || h.Get("Access-Control-Allow-Methods") != "PUT" || h.Get("Access-Control-Allow-Credentials") != "" {
				t.Fatal(base, tc, w.Code, h, w.Body.String())
			}
		}
	}
}
