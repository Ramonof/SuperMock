package rest

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestOrderedRequestVariableDefinitions(t *testing.T) {
	var stub models.RestStub
	err := json.Unmarshal([]byte(`{"name":"variables","path":"/notes","method":"POST","type":"template","response_body":"{{{before}}}/{{{state 'note'}}}/{{{after}}}","response_headers":"{\"X-Change\":\"{{after}}\"}","request_conditions":{"stateOperations":[{"operation":"SET_VARIABLE","key":"before","value":"{{state 'note'}}"},{"operation":"SET","key":"note","value":"{{before}}{{request.body}}"},{"operation":"SET_VARIABLE","key":"after","value":"{{state 'note'}}!"}]}}`), &stub)
	if err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil {
		t.Fatal(err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	svc := New(nil, store, store, store, store)
	for _, c := range []struct{ body, want, header string }{{"A", "/A/A!", "A!"}, {"B", "A/AB/AB!", "AB!"}} {
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("POST", "/projects/1/notes", strings.NewReader(c.body)))
		if w.Code != 200 || w.Body.String() != c.want || w.Header().Get("X-Change") != c.header || len(store.state) != 1 {
			t.Fatal(w.Code, w.Body.String(), w.Header(), store.state)
		}
	}
}

func TestRequestVariablesWithoutStateStorage(t *testing.T) {
	var stub models.RestStub
	err := json.Unmarshal([]byte(`{"name":"local","path":"/notes","method":"POST","type":"template","response_body":"{{state}}/{{upper state}}/{{{text}}}","response_headers":"{\"X-Local\":\"{{val 'header' assign='state'}}{{state}}\"}","request_conditions":{"stateOperations":[{"operation":"SET_VARIABLE","key":"text","value":"{{request.body}}"},{"operation":"SET_VARIABLE","key":"state","value":"{{text}}"},{"operation":"SET_VARIABLE","key":"text","value":"{{text}}!"}]}}`), &stub)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	svc := newTestService(&testStore{stubs: []models.RestStub{stub}})
	for _, body := range []string{"a", "b"} {
		w := httptest.NewRecorder()
		svc.ServeStub(w, httptest.NewRequest("POST", "/projects/1/notes", strings.NewReader(body)))
		if w.Code != 200 || w.Body.String() != body+"/"+strings.ToUpper(body)+"/"+body+"!" || w.Header().Get("X-Local") != "header" {
			t.Fatal(w.Code, w.Body.String(), w.Header())
		}
	}
}

func TestInvalidRequestVariableDefinitions(t *testing.T) {
	for _, rule := range []string{
		`{"key":"request","value":"x"}`, `{"key":"originalResponse","value":"x"}`, `{"key":"{{request.method}}","value":"x"}`,
		`{"key":"v"}`, `{"key":"v","value":"{{v}}"}`, `{"key":"v","value":"x","context":"other"}`,
	} {
		var op models.StateOperation
		if err := json.Unmarshal([]byte(rule), &op); err != nil {
			t.Fatal(err)
		}
		op.Operation = "SET_VARIABLE"
		if _, err := validateStateOperations([]models.StateOperation{op}); err == nil {
			t.Fatal(rule)
		}
	}
}
