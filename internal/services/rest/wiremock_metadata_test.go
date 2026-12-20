package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

func TestWireUserMetadataSurvivesNativeAndOpenAPI(t *testing.T) {
	const raw = `{"name":"stock","metadata":{"team":"retail","tags":["fast",null],"outer":{"inner":42},"id":9007199254740993,"supermockExtra":false,"supermockDataSource":{"name":"catalog","allowEmpty":true}},"request":{"urlPath":"/stock","method":"GET"},"response":{"body":"ok"}}`
	var mapping wireMapping
	if err := json.Unmarshal([]byte(raw), &mapping); err != nil {
		t.Fatal(err)
	}
	stub, err := mapping.stub(1)
	if err != nil || stub.CSVBinding() == nil || stub.CSVBinding().Name != "catalog" || stub.RequestConditions.Count() != 0 {
		t.Fatal(stub, err)
	}
	check := func(s models.RestStub) {
		t.Helper()
		if s.RequestConditions == nil || len(s.RequestConditions.Metadata) != 5 || s.RequestConditions.Metadata["supermockDataSource"] != nil {
			t.Fatal(s.RequestConditions)
		}
		m, err := mappingFromStub(s)
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]json.RawMessage
		if err = json.Unmarshal(m.Metadata, &values); err != nil {
			t.Fatal(err)
		}
		for key, want := range map[string]string{"team": `"retail"`, "tags": `["fast",null]`, "outer": `{"inner":42}`, "id": "9007199254740993", "supermockExtra": "false", "supermockDataSource": `{"name":"catalog","allowEmpty":true}`} {
			if string(values[key]) != want {
				t.Fatalf("%s: %s", key, m.Metadata)
			}
		}
	}
	data, err := json.Marshal(stub)
	if err != nil {
		t.Fatal(err)
	}
	var native models.RestStub
	if err = json.Unmarshal(data, &native); err != nil {
		t.Fatal(err)
	}
	check(native)
	service := newTestService(&testStore{stubs: []models.RestStub{native}})
	out := httptest.NewRecorder()
	service.ExportOpenAPI(out, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": "1"}))
	dest := &testStore{}
	w := httptest.NewRecorder()
	newTestService(dest).ImportOpenAPI(w, mux.SetURLVars(httptest.NewRequest("POST", "/", out.Body), map[string]string{"project_id": "2"}))
	if w.Code != 200 || len(dest.saved) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	check(dest.saved[0])
}

func TestWireMetadataDoesNotChangeRoute(t *testing.T) {
	const raw = `{"name":"a","request":{"method":"GET","urlPath":"/tagged","headers":{"X-Mode":{"equalTo":"test"}}},"response":{"body":"ok"},"metadata":{"team":"one"}}`
	var m wireMapping
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil || stub.RequestConditions.Count() != 1 {
		t.Fatal(stub, err)
	}
	store := &testStore{stubs: []models.RestStub{stub}}
	service := newTestService(store)
	req := httptest.NewRequest("GET", "/projects/1/tagged", nil)
	req.Header.Set("X-Mode", "test")
	w := httptest.NewRecorder()
	service.ServeStub(w, req)
	if w.Code != 200 || w.Body.String() != "ok" {
		t.Fatal(w.Code, w.Body.String())
	}
	other := m
	other.Name = "b"
	other.Metadata = json.RawMessage(`{"team":"two"}`)
	if _, status, err := compileWireMappings(1, []wireMapping{m, other}); status != 409 || err == nil {
		t.Fatal(status, err)
	}
	for _, raw := range []string{`[]`, `false`, `"bad"`} {
		other.Metadata = json.RawMessage(raw)
		if _, err := other.stub(1); err == nil {
			t.Fatal(raw)
		}
	}
	var c models.RequestConditions
	if err := json.Unmarshal([]byte(`{"metadata":{"supermockStateOperations":[]}}`), &c); err == nil {
		t.Fatal("managed fields accepted as annotations")
	}
	before, tag, err := wireSnapshot(store.stubs)
	if err != nil || !strings.Contains(string(before), `"team":"one"`) {
		t.Fatal(string(before), err)
	}
	stub.RequestConditions.Metadata["team"] = json.RawMessage(`"three"`)
	if _, next, err := wireSnapshot(store.stubs); err != nil || next == tag {
		t.Fatal(next, err)
	}
}
