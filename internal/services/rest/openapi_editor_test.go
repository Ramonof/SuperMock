package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func TestOpenAPIEditorRevision(t *testing.T) {
	store := &widgetStore{}
	service := New(nil, store, store, store, store)
	call := func(method, query string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := mux.SetURLVars(httptest.NewRequest(method, "/contract?"+query, strings.NewReader(widgetContract)), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		service.ManageOpenAPIContract(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, query, w.Code, w.Body)
		}
		return w
	}
	read := func(wantRevision, document, mode string) {
		t.Helper()
		w := call("GET", "view=editor", 200)
		var result struct {
			Revision, Document, Mode string
			Enabled                  bool
		}
		err := json.Unmarshal(w.Body.Bytes(), &result)
		if err != nil || result.Revision != wantRevision || result.Document != document || result.Mode != mode || result.Enabled != (document != "") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(result, err, w.Header())
		}
	}
	read("0", "", "off")
	call("PUT", "revision=0&mode=soft", 204)
	read("1", widgetContract, "soft")
	call("PUT", "revision=0", 409)
	call("PUT", "revision=1", 204)
	call("DELETE", "revision=1", 409)
	call("PUT", "revision=%ZZ", 400)
	call("DELETE", "revision=%ZZ", 400)
	read("2", widgetContract, "hard")
	for _, q := range []string{"revision=", "revision=-1", "revision=1&revision=2", "revision=text", "revision=99999999999999999999"} {
		call("PUT", q, 400)
	}
	call("DELETE", "revision=0", 400)
	call("DELETE", "revision=2", 204)
	read("0", "", "off")
	call("PUT", "revision=2", 409)
	call("PUT", "", 204)
	call("DELETE", "", 204)
}
