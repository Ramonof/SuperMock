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
	for _, binding := range []models.CSVBinding{{Name: "catalog", Kind: "database"}, {Name: "catalog", AllowEmpty: true}, {Name: "catalog", SourceProjectID: 2}, {Name: "catalog", SourceProjectID: 3, Kind: "database", AllowEmpty: true}} {
		stub := models.RestStub{Name: "stock", Method: "GET", Path: "/stock", Type: "text", ResponseBody: "ok", ResponseStatus: 200, RequestConditions: &models.RequestConditions{DataSource: &binding}}
		m, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		if m.Request.CustomMatcher == nil {
			t.Fatal(binding)
		}
		restored, err := m.stub(1)
		if err != nil || restored.CSVBinding() == nil || *restored.CSVBinding() != binding {
			t.Fatal(binding, err)
		}
	}
}

func TestWireDatabaseIDWithoutMetadata(t *testing.T) {
	raw := json.RawMessage(`{"name":"data-exists","parameters":{"id":"database:stock","query":"sku = 'tea'"}}`)
	binding, err := decodeWireDataExists(raw, nil)
	if err != nil || binding.Kind != "database" || binding.Name != "stock" || binding.Where != "sku = 'tea'" {
		t.Fatal(binding, err)
	}
	stub := models.RestStub{Name: "stock", Method: "GET", Path: "/stock", Type: "text", ResponseBody: "ok", ResponseStatus: 200,
		RequestConditions: &models.RequestConditions{DataSource: binding}}
	m, err := mappingFromStub(stub)
	if err != nil || string(m.Request.CustomMatcher) != string(raw) {
		t.Fatal(m, err)
	}
	m.Metadata = nil
	imported, err := m.stub(1)
	if err != nil || imported.CSVBinding() == nil || *imported.CSVBinding() != *binding {
		t.Fatal(imported, err)
	}
	if _, err := decodeWireDataExists(raw, &models.CSVBinding{Name: "stock", Kind: "csv", Where: binding.Where}); err == nil {
		t.Fatal("explicit database ID was silently changed to CSV")
	}
	legacy := json.RawMessage(strings.Replace(string(raw), "database:stock", "stock", 1))
	if got, err := decodeWireDataExists(legacy, binding); err != nil || *got != *binding {
		t.Fatal(got, err)
	}
	for _, id := range []string{"database:", "database:../stock", "database:2:stock", "csv:stock"} {
		if _, err := decodeWireDataExists(json.RawMessage(strings.Replace(string(raw), "database:stock", id, 1)), nil); err == nil {
			t.Fatal(id)
		}
	}
}

func TestWireDataExistsOptionalResults(t *testing.T) {
	const raw = `{"request":{"method":"GET","urlPath":"/stock","customMatcher":{"name":"data-exists","parameters":{"id":"catalog","query":"sku = '{{request.query.sku}}'","matcherEnabled":false}}},"response":{"body":"item={{data.items.0.name}}","transformers":["response-template"]}}`
	for _, flag := range []string{"true", "false", "null", "1", `"false"`} {
		var m wireMapping
		if err := json.Unmarshal([]byte(strings.Replace(raw, "false", flag, 1)), &m); err != nil {
			t.Fatal(err)
		}
		stub, err := m.stub(1)
		if flag != "true" && flag != "false" {
			if err == nil {
				t.Fatal(flag)
			}
			continue
		}
		if err != nil || stub.CSVBinding().AllowEmpty != (flag == "false") {
			t.Fatal(stub, err)
		}
		exported, err := mappingFromStub(stub)
		if err != nil {
			t.Fatal(err)
		}
		exported.Metadata = nil
		restored, err := exported.stub(1)
		if err != nil || *restored.CSVBinding() != *stub.CSVBinding() {
			t.Fatal(restored, err)
		}
		restored.ID = 1
		store := &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{restored}}, data: "sku,name\n42,Paper\n"}
		service := New(nil, store, store, store, store)
		for _, sku := range []string{"42", "99"} {
			w := httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("GET", "/projects/1/stock?sku="+sku, nil))
			if sku == "42" {
				if w.Code != 200 || w.Body.String() != "item=Paper" {
					t.Fatal(flag, w.Code, w.Body.String())
				}
			} else if flag == "false" {
				if w.Code != 200 || w.Body.String() != "item=" {
					t.Fatal(w.Code, w.Body.String())
				}
			} else if w.Code != 404 {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	opt := json.RawMessage(`{"name":"data-exists","parameters":{"id":"database:stock","matcherEnabled":false}}`)
	binding, err := decodeWireDataExists(opt, nil)
	if err != nil || !binding.AllowEmpty || binding.Kind != "database" {
		t.Fatal(binding, err)
	}
	if _, err = decodeWireDataExists(opt, &models.CSVBinding{Name: "stock", Kind: "database"}); err == nil {
		t.Fatal("accepted conflicting allowEmpty")
	}
}

func TestWireProjectSourceKeepsOwnerWithoutMetadata(t *testing.T) {
	const mapping = `{"request":{"method":"GET","urlPath":"/stock","customMatcher":{"name":"data-exists","parameters":{"id":"project:1:catalog","query":"label = '{{request.query.item}}'"}}},"response":{"body":"{{data.items.0.label}}","transformers":["response-template"]}}`
	var m wireMapping
	if err := json.Unmarshal([]byte(mapping), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(2)
	if err != nil || stub.CSVBinding() == nil || stub.CSVBinding().SourceProjectID != 1 {
		t.Fatal(err, stub.CSVBinding())
	}
	exported, err := mappingFromStub(stub)
	if err != nil || !strings.Contains(string(exported.Request.CustomMatcher), `"id":"project:1:catalog"`) {
		t.Fatal(err, string(exported.Request.CustomMatcher))
	}
	exported.Metadata = nil
	stub, err = exported.stub(2)
	if err != nil {
		t.Fatal(err)
	}
	stub.ID = 1
	store := &sharedBindingTestStore{bindingTestStore: &bindingTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}, data: "label\nlocal"}, shared: models.CSVSourceData{Contents: "label\nshared"}}
	service := New(nil, store, store, store, store)
	for item, want := range map[string]int{"shared": 200, "local": 404} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/2/stock?item="+item, nil))
		if w.Code != want || want == 200 && w.Body.String() != "shared" || store.reads != 0 {
			t.Fatal(item, w.Code, w.Body.String(), store.reads)
		}
	}
}

func TestWireProjectSourceRejectsAmbiguousIDs(t *testing.T) {
	for _, id := range []string{"project:", "project:0:stock", "project:01:stock", "project:+2:stock", "project:2147483648:stock", "project:2:", "project:2:database:", "project:2:project:3:stock", "project:3:csv:stock", "project:2:database:../stock"} {
		raw, _ := json.Marshal(wireDataExists{Name: "data-exists", Parameters: wireSourceQuery{ID: id}})
		if _, err := decodeWireDataExists(raw, nil); err == nil {
			t.Error(id)
		}
	}
	for _, params := range []string{`"id":"project:2:stock","id":"stock"`, `"id":"project:2:stock","query":"a=1","query":"a=2"`} {
		if _, err := decodeWireDataExists(json.RawMessage(`{"name":"data-exists","parameters":{`+params+`}}`), nil); err == nil {
			t.Error(params)
		}
	}
	raw := json.RawMessage(`{"name":"data-exists","parameters":{"id":"project:2:stock"}}`)
	for _, binding := range []models.CSVBinding{{Name: "stock"}, {Name: "stock", SourceProjectID: 1}, {Name: "stock", Kind: "database", SourceProjectID: 2}} {
		if _, err := decodeWireDataExists(raw, &binding); err == nil {
			t.Fatal("accepted conflicting metadata", binding)
		}
	}
}
