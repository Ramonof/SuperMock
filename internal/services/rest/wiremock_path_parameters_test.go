package rest

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestWireMockPathParametersRoundTripAndDispatch(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"urlPathTemplate":"/areas/{region}/invoice-{id}","pathParameters":{"region":{"equalTo":"a/b"},"id":{"matches":"[0-9]+"}}},"response":{"body":"found"}}`), &m); err != nil {
		t.Fatal(err)
	}
	stub, err := m.stub(7)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(stub.RequestConditions)
	if err != nil {
		t.Fatal(err)
	}
	stub.RequestConditions = nil
	if err := json.Unmarshal(data, &stub.RequestConditions); err != nil {
		t.Fatal(err)
	}
	mapping, err := mappingFromStub(stub)
	if err != nil || mapping.Request.Template != m.Request.Template || len(mapping.Request.PathParameters) != 2 || mapping.Request.Path != "" {
		t.Fatal(mapping, err)
	}
	stub, err = mapping.stub(7)
	if err != nil {
		t.Fatal(err)
	}
	fallback := models.RestStub{ID: 1, Name: "any", Method: "ANY", Path: "*", Type: "text", ResponseBody: "fallback"}
	service := newTestService(&testStore{stubs: []models.RestStub{fallback, stub}})
	for path, want := range map[string]string{"/areas/a%2Fb/invoice-42": "found", "/areas/a%2Fb/invoice-new": "fallback", "/areas/a/b/invoice-42": "fallback", "/areas/other/invoice-42": "fallback"} {
		w := httptest.NewRecorder()
		service.ServeStub(w, httptest.NewRequest("GET", "/projects/7"+path, nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	stub.Path = "/other/{region}"
	if validateRestStub(stub) == nil {
		t.Fatal("accepted inconsistent stored path")
	}
}

func TestWireMockPathParametersRequireDeclaredVariables(t *testing.T) {
	for _, req := range []string{
		`{"urlPath":"/orders","pathParameters":{"id":{"equalTo":"42"}}}`,
		`{"urlPathTemplate":"/orders/{id}","pathParameters":{"other":{"equalTo":"42"}}}`,
	} {
		var m wireMapping
		if err := json.Unmarshal([]byte(`{"request":`+req+`,"response":{"body":"ok"}}`), &m); err != nil {
			t.Fatal(err)
		}
		if _, err := m.stub(2); err == nil {
			t.Fatal(req)
		}
	}
}
