package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestAnyURLSelectsOnlyMatchingProjectRequests(t *testing.T) {
	fallback := models.RestStub{ID: 1, Method: "GET", Path: "*", Type: "text", ResponseBody: "fallback", QueryParams: `{"mode":"on"}`}
	param := models.RestStub{ID: 2, Method: "ANY", Path: "/{id}", Type: "text", ResponseBody: "parameter"}
	literal := models.RestStub{ID: 3, Method: "GET", Path: "/*", Type: "text", ResponseBody: "literal"}
	service := newTestService(&testStore{stubs: []models.RestStub{fallback, param, literal}})
	for _, tc := range []struct {
		method, url, body string
		status            int
	}{
		{"GET", "/projects/1?mode=on", "fallback", 200},
		{"GET", "/projects/1/?mode=on", "fallback", 200},
		{"GET", "/projects/1/a/b?mode=on", "fallback", 200},
		{"GET", "/projects/1/a?mode=on", "parameter", 200},
		{"GET", "/projects/1/*?mode=on", "literal", 200},
		{"GET", "/projects/1/a/b", "", 404},
		{"POST", "/projects/1/a/b?mode=on", "", 404},
		{"GET", "/outside?mode=on", "", 404},
		{"GET", "/projects/invalid?mode=on", "", 404},
	} {
		out := httptest.NewRecorder()
		service.ServeStub(out, httptest.NewRequest(tc.method, tc.url, nil))
		if out.Code != tc.status || (tc.body != "" && out.Body.String() != tc.body) {
			t.Errorf("%s %s returned %d %q", tc.method, tc.url, out.Code, out.Body.String())
		}
	}
}

func TestAnyURLWireMappings(t *testing.T) {
	for _, tc := range []struct {
		request string
		ok      bool
	}{
		{`{}`, true}, {`{"urlPattern":".*","method":"POST"}`, true},
		{`null`, false}, {`{"urlPath":""}`, false}, {`{"urlPath":null}`, false},
		{`{"urlPath":"*"}`, false}, {`{"urlPathTemplate":"*"}`, false},
		{`{"urlPattern":"^/subset"}`, false}, {`{"urlPattern":".*","urlPath":"/one"}`, false},
	} {
		store := &testStore{}
		input := `{"request":` + tc.request + `,"response":{"body":"fallback"}}`
		r := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(input)), map[string]string{"project_id": "1"})
		w := httptest.NewRecorder()
		newTestService(store).ImportWireMock(w, r)
		if !tc.ok {
			if w.Code != 400 || store.batchCalls != 0 {
				t.Errorf("%s returned %d, writes %d", input, w.Code, store.batchCalls)
			}
			continue
		}
		if w.Code != 200 || len(store.saved) != 1 || store.saved[0].Path != "*" {
			t.Fatalf("%s: %d, %+v", input, w.Code, store.saved)
		}
		m, err := mappingFromStub(store.saved[0])
		if err != nil {
			t.Fatal(err)
		}
		buf, err := json.Marshal(m.Request)
		if err != nil {
			t.Fatal(err)
		}
		if string(buf) != `{"method":"`+store.saved[0].Method+`","urlPattern":".*"}` {
			t.Errorf("unexpected exported request %s", buf)
		}
	}
}
