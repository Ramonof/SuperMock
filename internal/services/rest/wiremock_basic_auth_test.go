package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBasicAuthWireMockImportServeAndExport(t *testing.T) {
	vars := map[string]string{"project_id": "1"}
	const mapping = `{"request":{"urlPath":"/private","basicAuthCredentials":{"username":"alice","password":"p:aß"},"headers":{"X-Site":{"equalTo":"north"}}},"response":{"body":"private"}}`
	store := &testStore{}
	service := newTestService(store)
	out := httptest.NewRecorder()
	service.ImportWireMock(out, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(mapping)), vars))
	if out.Code != 200 || len(store.saved) != 1 {
		t.Fatalf("import failed: %d", out.Code)
	}
	stub := store.saved[0]
	serialized, err := stub.RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	var saved models.RequestConditions
	if err = saved.Scan(serialized); err != nil || saved.Count() != 2 {
		t.Fatal("conditions failed storage round trip", err)
	}
	stub.RequestConditions = &saved
	store.stubs = []models.RestStub{stub}
	for _, tc := range []struct {
		user, pass, site string
		duplicate        bool
		status           int
	}{
		{"alice", "p:aß", "north", false, 200},
		{"alice", "p:aß", "south", false, 404},
		{"alice", "wrong", "north", false, 404},
		{"bob", "p:aß", "north", false, 404},
		{"alice", "p:aß", "north", true, 404},
		{"", "", "north", false, 404},
	} {
		req := httptest.NewRequest("GET", "/projects/1/private", nil)
		if tc.user != "" {
			req.SetBasicAuth(tc.user, tc.pass)
			req.Header.Set("Authorization", strings.Replace(req.Header.Get("Authorization"), "Basic", "basic", 1))
		}
		if tc.duplicate {
			req.Header.Add("Authorization", req.Header.Get("Authorization"))
		}
		req.Header.Set("X-Site", tc.site)
		w := httptest.NewRecorder()
		service.ServeStub(w, req)
		if w.Code != tc.status {
			t.Fatalf("unexpected response %d, want %d", w.Code, tc.status)
		}
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	var credentials models.BasicAuthCredentials
	if json.Unmarshal(m.Request.BasicAuthCredentials, &credentials) != nil || credentials.Username != "alice" || credentials.Password != "p:aß" {
		t.Fatal("WireMock export lost credentials")
	}
	req := httptest.NewRequest("GET", "/private", nil)
	req.Header.Set("X-Site", "north")
	if differences := saved.MismatchedRequestFields(req); len(differences) != 1 || differences[0] != "basic authentication" {
		t.Fatal("unexpected diagnostics")
	}
}

func TestInvalidBasicAuthRejectsWholeWireMockImport(t *testing.T) {
	for _, credentials := range []string{`null`, `{}`, `{"username":""}`, `{"username":"a:b","password":"x"}`, `{"username":"a","password":false}`, `{"username":"a","password":"x","other":1}`} {
		store := &testStore{}
		src := `{"mappings":[{"request":{"urlPath":"/one"},"response":{}},{"request":{"urlPath":"/two","basicAuthCredentials":` + credentials + `},"response":{}}]}`
		w := httptest.NewRecorder()
		newTestService(store).ImportWireMock(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(src)), map[string]string{"project_id": "1"}))
		if w.Code != 400 || store.batchCalls != 0 {
			t.Fatal("invalid credentials reached storage", w.Code)
		}
		var native models.RequestConditions
		if json.Unmarshal([]byte(`{"basicAuthCredentials":`+credentials+`}`), &native) == nil {
			t.Fatal("native API accepted invalid matcher")
		}
	}
}
