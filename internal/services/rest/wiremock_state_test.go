package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireStateRequirements(t *testing.T) {
	const raw = `{"request":{"method":"GET","urlPath":"/basket","customMatcher":{"name":"require-state","parameters":{"requirements":[
 {"context":"{{request.headers.Session}}","key":"item","equalToJson":{"qty":2},"ignoreExtraElements":true},
 {"key":"enabled","equalTo":"YES","caseInsensitive":true},
 {"key":"closed","absent":true}
 ]}}},"response":{"body":"available"}}`
	var m wireMapping
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(1)
	if err != nil || len(stub.StateMatchers()) != 3 {
		t.Fatal(stub, err)
	}
	exported, err := mappingFromStub(stub)
	if err != nil || !isWireState(exported.Request.CustomMatcher) || strings.Contains(string(exported.Metadata), "supermockStateMatchers") || strings.Contains(string(exported.Request.CustomMatcher), `"matcher"`) {
		t.Fatal(exported, err)
	}
	restored, err := exported.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	restored.ID = 1
	store := &stateSettingsTestStore{stateTestStore: &stateTestStore{testStore: &testStore{stubs: []models.RestStub{restored}}, state: stateTable{
		{"A", "item"}: `{"qty":2,"code":1}`, {"B", "item"}: `{"qty":3}`, {"app", "enabled"}: "yes",
	}}, expression: "app"}
	service := New(nil, store, store, store, store)
	get := func(session string, want int) {
		t.Helper()
		r := httptest.NewRequest("GET", "/projects/1/basket", nil)
		r.Header.Set("Session", session)
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != want || want == 200 && w.Body.String() != "available" {
			t.Fatal(session, w.Code, w.Body.String())
		}
	}
	get("A", 200)
	get("B", 404)
	get("", 404)
	store.state[[2]string{"app", "closed"}] = ""
	get("A", 404)
}

func TestWireStatePatterns(t *testing.T) {
	for _, tc := range []struct {
		pattern, value string
		present, want  bool
	}{
		{`"equalTo":""`, "", true, true}, {`"equalTo":""`, "", false, false},
		{`"absent":true`, "", true, false}, {`"absent":true`, "", false, true},
		{`"matchesXPath":"/cart/item"`, "<cart><item/></cart>", true, true},
		{`"or":[{"absent":true},{"matchesJsonPath":"$.id"}]`, "", false, true},
		{`"not":{"absent":true}`, "", false, false},
		{`"binaryEqualTo":""`, "", false, false},
	} {
		raw := []byte(`{"name":"require-state","parameters":{"requirements":[{"key":"k",` + tc.pattern + `}]}}`)
		rules, err := decodeWireState(raw)
		if err != nil || rules[0].Matches(tc.value, tc.present) != tc.want {
			t.Fatal(tc, err)
		}
	}
}

func TestWireStateInvalidAndLegacy(t *testing.T) {
	for _, bad := range []string{`[]`, `null`, `[null]`, `[{}]`, `[{"key":"k"}]`, `[{"key":"{{request.body}}","absent":true}]`, `[{"key":"k","context":null,"absent":true}]`, `[{"key":"a","key":"b","absent":true}]`, `[{"key":"k","matches":"["}]`, `[{"key":"k","extra":true,"equalTo":"a"}]`} {
		matcher := json.RawMessage(`{"name":"require-state","parameters":{"requirements":` + bad + `}}`)
		if _, err := decodeWireState(matcher); err == nil {
			t.Fatal(bad)
		}
	}
	m := wireMapping{Request: &wireRequest{Path: "/legacy"}, Response: &wireResponse{}, Metadata: json.RawMessage(`{"supermockStateMatchers":[{"key":"flag","matcher":{"equalTo":"yes"}}]}`)}
	legacy, err := m.stub(1)
	if err != nil || !legacy.StateMatchers()[0].Matches("yes", true) {
		t.Fatal(legacy, err)
	}
	m.Request.CustomMatcher = json.RawMessage(`{"name":"require-state","parameters":{"requirements":[{"key":"k","absent":true}]}}`)
	if _, err := m.stub(1); err == nil {
		t.Fatal("two sources for state requirements")
	}
	legacy.RequestConditions.DataSource = &models.CSVBinding{Name: "stock"}
	exported, err := mappingFromStub(legacy)
	if err != nil || !strings.Contains(string(exported.Request.CustomMatcher), "data-exists") || !strings.Contains(string(exported.Metadata), "supermockStateMatchers") {
		t.Fatal(err, exported)
	}
	restored, err := exported.stub(1)
	if err != nil || len(restored.StateMatchers()) != 1 || restored.CSVBinding() == nil {
		t.Fatal(restored, err)
	}
}
