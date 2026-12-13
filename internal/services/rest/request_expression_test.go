package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRequestExpressionSelectsBeforeServing(t *testing.T) {
	expr := "{{eq (jsonPath request.body '$.item') request.path.id}}"
	stub := models.RestStub{ID: 1, ProjectId: 1, Name: "matching", Path: "/order/{id}", Method: "POST", Type: "template", ResponseBody: "{{jsonPath request.body '$.item'}}", RequestConditions: &models.RequestConditions{Expression: &expr}}
	other := stub
	other.ID, other.Name, other.Type, other.ResponseBody, other.RequestConditions = 2, "fallback", "text", "fallback", nil
	wire, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := wire.stub(1)
	if err != nil || restored.RequestConditions == nil || restored.RequestConditions.Expression == nil || *restored.RequestConditions.Expression != expr {
		t.Fatal("mapping roundtrip", err)
	}
	raw, err := restored.RequestConditions.Value()
	if err != nil {
		t.Fatal(err)
	}
	var settings models.RequestConditions
	if err = settings.Scan(raw); err != nil || settings.Count() != 1 {
		t.Fatal("storage", settings, err)
	}
	input := "{\"item\":\"pen\"}"
	for _, tc := range []struct{ expression, body, want string }{
		{expr, input, "pen"}, {expr, "{}", "fallback"}, {expr, "not JSON", "fallback"},
		{"{{lt request.query.from.[0] request.query.to.[0]}}", input, "pen"},
		{"{{eq request.headers.X-Item.[0] request.path.id}}", input, "pen"},
		{"{{matches request.headers.X-Item.[0] 'p[a-z]+'}}", input, "pen"},
		{"{{matches request.headers.X-Item.[0] 'p[0-9]+'}}", input, "fallback"},
		{"true ", input, "fallback"}, {"TRUE", input, "fallback"},
	} {
		stub.RequestConditions.Expression = &tc.expression
		if err := validateMatchExpression(tc.expression); err != nil {
			t.Fatal(tc.expression, err)
		}
		service := newTestService(&testStore{stubs: []models.RestStub{other, stub}})
		r := httptest.NewRequest("POST", "/projects/1/order/pen?from=2026-01&to=2026-02", strings.NewReader(tc.body))
		r.Header.Set("X-Item", "pen")
		w := httptest.NewRecorder()
		service.ServeStub(w, r)
		if w.Code != 200 || w.Body.String() != tc.want {
			t.Errorf("%s: %d %q", tc.expression, w.Code, w.Body)
		}
	}
}

func TestRequestExpressionReadsBodyOnlyWhenNeeded(t *testing.T) {
	for _, tc := range []struct {
		expression string
		code       int
	}{{"{{eq request.method 'POST'}}", 200}, {"{{request.body}}", 413}, {"no match", 404}} {
		stub := models.RestStub{ID: 1, Name: "rule", Method: "POST", Path: "/x", Type: "text", RequestConditions: &models.RequestConditions{Expression: &tc.expression}}
		store := &testStore{stubs: []models.RestStub{stub}}
		s := newTestService(store)
		req := httptest.NewRequest("POST", "/projects/1/x", strings.NewReader(strings.Repeat("x", (1<<20)+1)))
		w := httptest.NewRecorder()
		s.ServeStub(w, req)
		if w.Code != tc.code {
			t.Errorf("%s: %d %s", tc.expression, w.Code, w.Body)
		}
	}
	for _, expr := range []string{" ", "{{unknownHelper bad}}", strings.Repeat("x", 65537)} {
		if err := validateMatchExpression(expr); err == nil {
			t.Fatal("accepted invalid matcher")
		}
	}
	var c models.RequestConditions
	if json.Unmarshal([]byte("{\"expression\":false}"), &c) == nil {
		t.Fatal("accepted non-string expression")
	}
}
