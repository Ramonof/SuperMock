package rest

import (
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicSandboxes(t *testing.T) {
	router := mux.NewRouter()
	RegisterSandboxes(router)
	call := func(method, path, body, session string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/sandboxes"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer secret")
		r.Header.Set("Content-Type", "application/json")
		if session != "" {
			r.Header.Set(sandboxHeader, session)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "secret") {
			t.Fatalf("%s %s: %d %.160s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	page := call("GET", "", "", "", 200)
	var catalogue []sandboxExample
	if json.Unmarshal(call("GET", "/catalog.json", "", "", 200).Body.Bytes(), &catalogue) != nil || len(catalogue) != 15 {
		t.Fatal("catalogue")
	}
	for _, e := range catalogue {
		if !strings.Contains(page.Body.String(), `value="`+e.Slug+`"`) {
			t.Error("missing example", e)
		}
		w := call(e.Method(), "/"+e.Slug+e.Path, e.Body, "", 200)
		if !json.Valid(w.Body.Bytes()) {
			t.Error(e.Slug, "bad response")
		}
	}
	for _, path := range []string{"/google-sign-in/login", "/saml-idp/metadata", "/custom/users", "/github/api/v1/projects", "/github/projects/1"} {
		call("GET", path, "", "", 404)
	}
	const issues = "/github/repos/demo/shop/issues"
	one := call("POST", issues, `{"title":"isolated"}`, "", 201).Header().Get(sandboxHeader)
	if one == "" {
		t.Fatal("missing sandbox session")
	}
	if !strings.Contains(call("GET", issues+"/1", "", one, 200).Body.String(), "isolated") {
		t.Fatal("missing issue")
	}
	call("GET", issues+"/1", "", "", 404)
	call("GET", "/stripe/v1/customers", "", one, 410)
	call("GET", issues, "", "invalid", 410)
	call("POST", issues, strings.Repeat("a", (16<<10)+1), "", 413)
	for range 30 {
		call("GET", issues+"/1", "", one, 200)
	}
	call("GET", issues+"/1", "", one, 410)
}
