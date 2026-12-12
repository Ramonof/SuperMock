package rest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type stateTable map[[2]string]string

func (s stateTable) Get(c, k string) (*string, error) {
	v, ok := s[[2]string{c, k}]
	if !ok {
		return nil, nil
	}
	return &v, nil
}
func (s stateTable) Set(c, k, v string) error { s[[2]string{c, k}] = v; return nil }
func (s stateTable) Delete(c, k string) error { delete(s, [2]string{c, k}); return nil }
func (s stateTable) DeleteContext(c string) error {
	for k := range s {
		if k[0] == c {
			delete(s, k)
		}
	}
	return nil
}

type stateTestStore struct {
	*testStore
	state stateTable
}

func (s *stateTestStore) ReadDynamicState(_ context.Context, id int, c, k string) (*string, error) {
	return s.state.Get(c, k)
}
func (s *stateTestStore) WithDynamicState(_ context.Context, id int, apply func(models.DynamicState) error) error {
	next := stateTable{}
	for k, v := range s.state {
		next[k] = v
	}
	if err := apply(next); err != nil {
		return err
	}
	s.state = next
	return nil
}
func TestStateOperationsRenderAndRollBack(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"name":"cart","method":"POST","path":"/cart/{id}","type":"template","response_body":"{{{state request.path.id context=request.headers.Session}}}","request_conditions":{"stateOperations":[{"operation":"SET","context":"{{request.headers.Session}}","key":"{{request.path.id}}","value":"{{previousValue}}{{request.body}}"}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	if err := validateRestStub(stub); err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil || len(stub.StateOperations()) != 1 {
		t.Fatal(stub, err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	srv := New(nil, store, store, store, store)
	call := func(method, session, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/projects/1/cart/sku", strings.NewReader(body))
		req.Header.Set("Session", session)
		w := httptest.NewRecorder()
		srv.ServeStub(w, req)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("GET", "one", "ignored", 404)
	if len(store.state) != 0 {
		t.Fatal(store.state)
	}
	if got := call("POST", "one", "<tea>", 200); got != "<tea>" {
		t.Fatal(got)
	}
	if got := call("POST", "one", "&milk", 200); got != "<tea>&milk" {
		t.Fatal(got)
	}
	call("POST", "two", "coffee", 200)
	store.stubs[0].ResponseHeaders = `{"X-Bad":"{{{request.body}}}"}`
	call("POST", "one", "bad\nheader", 400)
	if got := store.state[[2]string{"one", "sku"}]; got != "<tea>&milk" {
		t.Fatal(got)
	}
	store.stubs[0].ResponseHeaders = ""
	store.stubs[0].RequestConditions.StateOperations = []models.StateOperation{{Operation: "DELETE_CONTEXT", Context: "{{request.headers.Session}}"}}
	if got := call("POST", "one", "", 200); got != "" {
		t.Fatal(got)
	}
	if len(store.state) != 1 || store.state[[2]string{"two", "sku"}] != "coffee" {
		t.Fatal(store.state)
	}
}
func TestInvalidStateOperations(t *testing.T) {
	for _, raw := range []string{`{"operation":"GET","key":"a"}`, `{"operation":"SET","key":"a"}`, `{"operation":"DELETE","key":"a","value":""}`, `{"operation":"DELETE_CONTEXT","key":"a"}`, `{"operation":"SET","key":"{{bad}}","value":"v"}`} {
		var op models.StateOperation
		if err := json.Unmarshal([]byte(raw), &op); err != nil {
			t.Fatal(err)
		}
		if validateStateOperations([]models.StateOperation{op}) == nil {
			t.Fatal(raw)
		}
	}
	if ValidateMessageTemplate(`{{state}}`) == nil || ValidateMessageTemplate(`{{state 'a' typo=1}}`) == nil {
		t.Fatal("invalid helper accepted")
	}
	r := templateRenderer{stateLookup: func(name, key string) (*string, error) { return nil, errors.New("unavailable") }}
	if _, err := r.render(`{{state 'a'}}`, 100); err == nil {
		t.Fatal("read error suppressed")
	}
}

func TestDefaultStateContextUsesRequestAndExplicitOverride(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"name":"set","path":"/set","method":"POST","type":"template","request_conditions":{"stateOperations":[{"operation":"SET","key":"item","value":"{{request.body}}"}]},"response_body":"{{state 'item'}}/{{state 'item' context='two'}}"}`), &stub); err != nil {
		t.Fatal(err)
	}
	store := &stateSettingsTestStore{stateTestStore: &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}, expression: "{{request.headers.Session}}"}
	srv := New(nil, store, store, store, store)
	for _, tc := range []struct {
		session, value, want string
		status               int
	}{{"two", "B", "B/B", 200}, {"one", "A", "A/B", 200}, {"", "missing", "", 500}} {
		req := httptest.NewRequest("POST", "/projects/1/set", strings.NewReader(tc.value))
		req.Header.Set("Session", tc.session)
		w := httptest.NewRecorder()
		srv.ServeStub(w, req)
		if w.Code != tc.status || w.Code == 200 && w.Body.String() != tc.want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if len(store.state) != 2 {
		t.Fatal(store.state)
	}
}

type stateSettingsTestStore struct {
	*stateTestStore
	expression string
}

func (s *stateSettingsTestStore) DefaultStateContext(context.Context, int) (string, error) {
	return s.expression, nil
}
func (s *stateSettingsTestStore) PutDefaultStateContext(_ context.Context, _ int, v string) error {
	s.expression = v
	return nil
}
