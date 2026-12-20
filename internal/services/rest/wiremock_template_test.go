package rest

import (
	"SuperStub/internal/domain/models"
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestWireMockResponseTemplateRoundTrip(t *testing.T) {
	var m wireMapping
	if err := json.Unmarshal([]byte(`{"request":{"method":"GET","urlPathTemplate":"/hello/{name}"},"response":{"transformers":["response-template"],"body":"Hello {{request.path.[1]}}"}}`), &m); err != nil {
		t.Fatal(err)
	}
	s, err := m.stub(7)
	if err != nil {
		t.Fatal(err)
	}
	if s.Type != "template" {
		t.Fatal(s.Type)
	}
	w := httptest.NewRecorder()
	newTestService(&testStore{stubs: []models.RestStub{s}}).ServeStub(w, httptest.NewRequest("GET", "/projects/7/hello/Ada", nil))
	if w.Code != 200 || w.Body.String() != "Hello Ada" {
		t.Fatal(w.Code, w.Body.String())
	}
	mapping, err := mappingFromStub(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(mapping.Response.Transformers) != 1 || mapping.Response.Transformers[0] != "response-template" || *mapping.Response.Body != s.ResponseBody {
		t.Fatal(mapping.Response)
	}
	m.Response.Transformers = nil
	literal, err := m.stub(7)
	if err != nil || literal.Type != "text" {
		t.Fatal(literal, err)
	}
}
func TestImportWireMockRejectsUnsupportedTransformerBehavior(t *testing.T) {
	for _, response := range []string{`{"transformers":["other"]}`, `{"transformers":["response-template"],"body":"{{unknownHelper}}"}`} {
		var m wireMapping
		if err := json.Unmarshal([]byte(`{"request":{"urlPath":"/hello"},"response":`+response+`}`), &m); err != nil {
			t.Fatal(err)
		}
		if _, err := m.stub(2); err == nil {
			t.Fatal("accepted", response)
		}
	}
}

func TestWireMockRejectsDynamicHeaderNamesAtDecode(t *testing.T) {
	var m wireMapping
	err := json.Unmarshal([]byte(`{"request":{"urlPath":"/hello"},"response":{"transformers":["response-template"],"headers":{"{{request.path}}":"invalid dynamic name"}}}`), &m)
	if err == nil || err.Error() != "invalid response header name" {
		t.Fatal("expected invalid header name", err)
	}
}
