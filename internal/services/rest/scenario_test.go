package rest

import (
	"encoding/json"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestScenarioMappingSurvivesOpenAPIVariant(t *testing.T) {
	seen := map[string]bool{}
	for _, rule := range []models.ScenarioRule{{Name: "Cart", Required: "Started", Next: "Full"}, {Name: "Cart", Required: "Full"}, {Name: "Delivery", Next: "Ready"}} {
		m := wireMapping{ScenarioName: rule.Name, RequiredState: rule.Required, NewState: rule.Next, Request: &wireRequest{Path: "/cart"}, Response: &wireResponse{}}
		stub, err := m.stub(2)
		if err != nil {
			t.Fatal(err)
		}
		if seen[stub.Name] {
			t.Fatalf("duplicate generated name %s", stub.Name)
		}
		seen[stub.Name] = true
		data, err := json.Marshal(variantFromStub(stub))
		if err != nil {
			t.Fatal(err)
		}
		var v openAPIVariant
		if err := json.Unmarshal(data, &v); err != nil {
			t.Fatal(err)
		}
		out, err := mappingFromStub(v.stub(7, "/cart", "ANY"))
		if err != nil || out.ScenarioName != rule.Name || out.RequiredState != rule.Required || out.NewState != rule.Next {
			t.Fatalf("rule %+v returned %+v, %v", rule, out, err)
		}
	}
	m := wireMapping{NewState: "Full", Request: &wireRequest{Path: "/cart"}, Response: &wireResponse{}}
	if _, err := m.stub(2); err == nil {
		t.Fatal("accepted transition without a scenario name")
	}
	var c models.RequestConditions
	for _, raw := range []string{`{"scenario":{"name":" "}}`, `{"scenario":{"name":"cart","newState":"\u0000"}}`, `{"scenario":{"name":"cart","invalid":true}}`} {
		if json.Unmarshal([]byte(raw), &c) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
