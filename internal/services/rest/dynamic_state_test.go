package rest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type stateTable map[[2]string]string

func TestStateWriterOnlyRejectsBodyWhenEvaluated(t *testing.T) {
	const limit = 1 << 20
	payload := strings.Repeat("x", limit+21)
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"method":"POST","name":"conditional","path":"/save","type":"template","response_body":"{{state 'note' context='test'}}","request_conditions":{"stateOperations":[{"operation":"SET","context":"test","key":"note","value":"{{#if request.query.useBody}}{{request.body}}{{else}}literal request.body{{/if}}"}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	for _, length := range []int64{int64(len(payload)), -1} {
		store := &stateSettingsTestStore{stateTestStore: &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}},
			expression: "{{request.body}}"}
		srv := New(nil, store, store, store, store)
		req := httptest.NewRequest("POST", "/projects/1/save", strings.NewReader(payload))
		req.ContentLength = length
		w := httptest.NewRecorder()
		srv.ServeStub(w, req)
		if w.Code != 200 || w.Body.String() != "literal request.body" {
			t.Fatal(length, w.Code, w.Body.String())
		}
		restored, err := io.ReadAll(req.Body)
		if err != nil || string(restored) != payload {
			t.Fatal(length, len(restored), err)
		}
		req = httptest.NewRequest("POST", "/projects/1/save?useBody=true", strings.NewReader(payload))
		req.ContentLength = length
		w = httptest.NewRecorder()
		srv.ServeStub(w, req)
		if w.Code != 413 || store.state[[2]string{"test", "note"}] != "literal request.body" {
			t.Fatal(length, w.Code, store.state)
		}
	}
}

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
		if _, err := validateStateOperations([]models.StateOperation{op}); err == nil {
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

func (s *stateTestStore) ReadStateValues(_ context.Context, project int, addresses []models.StateAddress) (map[models.StateAddress]string, error) {
	out := make(map[models.StateAddress]string)
	for _, a := range addresses {
		if v, ok := s.state[[2]string{a.Context, a.Key}]; ok {
			out[a] = v
		}
	}
	return out, nil
}
func TestStateMatchingUsesPreOperationStateAndPreservesRequestBody(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"id":1,"name":"add item","method":"POST","path":"/cart/{id}","type":"template","response_body":"{{request.body}}","request_conditions":{"stateMatchers":[{"key":"{{request.path.id}}","context":"{{request.body}}","matcher":{"absent":true}},{"key":"enabled","matcher":{"equalTo":"yes"}}],"bodyPatterns":[{"contains":"cart"}],"stateOperations":[{"key":"{{request.path.id}}","context":"{{request.body}}","operation":"SET","value":""}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	m, err := mappingFromStub(stub)
	if err != nil {
		t.Fatal(err)
	}
	stub, err = m.stub(1)
	if err != nil || len(stub.StateMatchers()) != 2 {
		t.Fatal(stub, err)
	}
	stub.ID = 1
	fallback := models.RestStub{ID: 2, Name: "fallback", Method: "POST", Path: stub.Path, Type: "text", ResponseBody: "occupied"}
	store := &stateSettingsTestStore{stateTestStore: &stateTestStore{testStore: &testStore{stubs: []models.RestStub{fallback, stub}}, state: stateTable{{"app", "enabled"}: "yes"}}, expression: "app"}
	s := New(nil, store, store, store, store)
	call := func(body string) string {
		w := httptest.NewRecorder()
		s.ServeStub(w, httptest.NewRequest("POST", "/projects/1/cart/item", strings.NewReader(body)))
		return w.Body.String()
	}
	for _, tc := range []struct{ body, want string }{{"wrong", "occupied"}, {"cart-A", "cart-A"}, {"cart-A", "occupied"}, {"cart-B", "cart-B"}} {
		if got := call(tc.body); got != tc.want {
			t.Fatal(tc, got)
		}
	}
	store.stubs = store.stubs[1:]
	call("cart-A")
	last := store.logs[len(store.logs)-1]
	if last.Matched || len(last.NearMisses) != 1 || strings.Join(last.NearMisses[0].Differences, ",") != "dynamic state" {
		t.Fatal(last.NearMisses)
	}
	if err := validateStateMatchers([]models.StateMatcher{{Key: "a"}}); err == nil {
		t.Fatal("missing matcher accepted")
	}
}

func (s stateTable) List(name string, limit int) ([]string, error) {
	var keys []string
	for k := range s {
		if k[0] == name {
			keys = append(keys, k[1])
		}
	}
	sort.Strings(keys)
	var values []string
	for _, k := range keys {
		values = append(values, s[[2]string{name, k}])
	}
	return values, nil
}
func (s *stateTestStore) ListDynamicState(_ context.Context, project int, name string, limit int) ([]string, error) {
	return s.state.List(name, limit)
}
func TestListStateFromMatchedRoute(t *testing.T) {
	stub := models.RestStub{ID: 1, Name: "cart", Path: "/list/{cart}", Type: "template", Method: "GET",
		ResponseBody: `{{listState request.path.cart}}|{{#each (listState request.path.cart)}}{{this}};{{/each}}|{{toJson (listState request.path.cart)}}`}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}},
		state: stateTable{{"a", "2"}: "Tea", {"a", "1"}: "Tea", {"b", "1"}: "private"}}
	srv := New(nil, store, store, store, store)
	for _, tc := range []struct {
		name, prefix string
		count        int
	}{{"a", "[Tea, Tea]|Tea;Tea;|", 2}, {"empty", "[]||", 0}} {
		w := httptest.NewRecorder()
		srv.ServeStub(w, httptest.NewRequest("GET", "/projects/1/list/"+tc.name, nil))
		tail, ok := strings.CutPrefix(w.Body.String(), tc.prefix)
		var values []string
		if w.Code != 200 || !ok || json.Unmarshal([]byte(tail), &values) != nil || len(values) != tc.count || tc.count > 0 && values[0] != "Tea" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	for _, bad := range []string{`{{listState}}`, `{{listState 'a' 'b'}}`, `{{listState 'a' context='b'}}`} {
		if ValidateMessageTemplate(bad) == nil {
			t.Fatal(bad)
		}
	}
}

func TestStateContextBlockNestingAndScope(t *testing.T) {
	values := stateTable{{"global", "item"}: "default", {"a", "item"}: "<A>", {"b", "item"}: "B"}
	r := templateRenderer{stateLookup: values.Get, defaultStateContext: func() (string, error) { return "global", nil }}
	source := `{{#each (array 'a' 'b') as |name|}}{{#stateContext name}}{{state 'item'}}({{#stateContext 'b'}}{{state 'item'}}{{/stateContext}}/{{state 'item' context='global'}}/{{state 'item'}}){{/stateContext}}{{/each}}:{{state 'item'}}`
	if got, err := r.render(source, 512); err != nil || got != "&lt;A&gt;(B/default/&lt;A&gt;)B(B/default/B):default" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{`{{stateContext 'a'}}`, `{{#stateContext}}{{/stateContext}}`, `{{#stateContext 'a' 'b'}}{{/stateContext}}`, `{{#stateContext 'a'}}`} {
		if ValidateMessageTemplate(bad) == nil {
			t.Fatal("accepted invalid block", bad)
		}
	}
	if _, err := r.render(source, 3); err == nil || r.scopedState != nil {
		t.Fatal("error leaked block context", err)
	}
}
