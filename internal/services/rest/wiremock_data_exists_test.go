package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestWireDataExistsImportServeAndExport(t *testing.T) {
	const mapping = `{"request":{"method":"GET","urlPath":"/stock","customMatcher":{"name":"data-exists","parameters":{"id":"catalog","query":"sku = '{{request.query.sku}}'"}}},"response":{"body":"{{data.items.0.name}}","transformers":["response-template"]}}`
	store := &bindingTestStore{testStore: &testStore{}, data: "sku,name\n42,Paper\n73,Pencil\n"}
	service := New(nil, store, store, store, store)
	w := httptest.NewRecorder()
	service.ImportWireMock(w, mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(mapping)), map[string]string{"project_id": "1"}))
	if w.Code != 200 || len(store.saved) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	stub := store.saved[0]
	if stub.CSVBinding() == nil || stub.CSVBinding().Name != "catalog" {
		t.Fatal(stub.CSVBinding())
	}
	exported, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	var matcher wireDataExists
	if err = json.Unmarshal(exported.Request.CustomMatcher, &matcher); err != nil || matcher.Name != "data-exists" || matcher.Parameters.ID != "catalog" || matcher.Parameters.Query != "sku = '{{request.query.sku}}'" {
		t.Fatal(matcher, err)
	}
	exported.Metadata = nil
	roundtrip, err := exported.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	roundtrip.ID = 1
	store.stubs = []models.RestStub{roundtrip}
	for _, tc := range []struct {
		query  string
		status int
		body   string
	}{{"?sku=42", 200, "Paper"}, {"?sku=00", 404, ""}, {"", 404, ""}} {
		out := httptest.NewRecorder()
		service.ServeStub(out, httptest.NewRequest("GET", "/projects/1/stock"+tc.query, nil))
		if out.Code != tc.status || tc.body != "" && out.Body.String() != tc.body {
			t.Fatal(tc, out.Code, out.Body.String())
		}
	}
}

func TestWireDataExistsRejectsAmbiguousOrUnsupportedMatchers(t *testing.T) {
	for _, raw := range []string{`null`, `{}`, `{"name":"data-exists","parameters":{"id":"catalog","query":null}}`, `{"name":"other","parameters":{"id":"catalog"}}`, `{"name":"data-exists","parameters":{"query":"a=1"}}`, `{"name":"data-exists","parameters":{"id":"catalog","extra":true}}`, `{"name":"data-exists","parameters":{"id":"../bad"}}`, `{"name":"data-exists","parameters":{"id":"catalog","query":"unchecked query"}}`} {
		m := wireMapping{Request: &wireRequest{CustomMatcher: json.RawMessage(raw)}, Response: &wireResponse{}}
		if _, err := m.stub(1); err == nil {
			t.Fatal(raw)
		}
	}
	m := wireMapping{Request: &wireRequest{CustomMatcher: json.RawMessage(`{"name":"data-exists","parameters":{"id":"catalog"}}`)}, Response: &wireResponse{}}
	for _, metadata := range []string{`{"supermockDataSource":{"name":"other"}}`, `{"supermockDataSource":{"name":"catalog","where":"a=1"}}`, `{"supermockDataSource":{"name":"catalog","allowEmpty":true}}`, `{"supermockDataSource":{"name":"catalog","sourceProjectId":2}}`} {
		m.Metadata = json.RawMessage(metadata)
		if _, err := m.stub(1); err == nil {
			t.Fatal(metadata)
		}
	}
}

func TestWireDataExistsNativeBindingsRoundTrip(t *testing.T) {
	for _, binding := range []models.CSVBinding{{Name: "catalog", Kind: "database"}, {Name: "catalog", AllowEmpty: true}, {Name: "catalog", SourceProjectID: 2}} {
		stub := models.RestStub{Name: "stock", Method: "GET", Path: "/stock", Type: "text", ResponseBody: "ok", ResponseStatus: 200, RequestConditions: &models.RequestConditions{DataSource: &binding}}
		m, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		if (m.Request.CustomMatcher != nil) != (binding.Kind == "database") {
			t.Fatal(binding)
		}
		restored, err := m.stub(1)
		if err != nil || restored.CSVBinding() == nil || *restored.CSVBinding() != binding {
			t.Fatal(binding, err)
		}
	}
}
