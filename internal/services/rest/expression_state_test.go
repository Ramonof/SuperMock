package rest

import (
	"context"
	"errors"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

type expressionTestStore struct {
	*stateSettingsTestStore
	reads, lists int
	fail         bool
}

func (s *expressionTestStore) ReadDynamicState(ctx context.Context, id int, name, key string) (*string, error) {
	s.reads++
	if s.fail {
		return nil, errors.New("private storage failure")
	}
	return s.stateTestStore.ReadDynamicState(ctx, id, name, key)
}
func (s *expressionTestStore) ListDynamicState(ctx context.Context, id int, name string, limit int) ([]string, error) {
	s.lists++
	return s.stateTestStore.ListDynamicState(ctx, id, name, limit)
}

func TestExpressionStateReadsAreLocalToSelection(t *testing.T) {
	rule := func(id int, expr, text string) models.RestStub {
		return models.RestStub{ID: id, ProjectId: 1, Name: text, Method: "POST", Path: "/items/{sku}", Type: "text", ResponseBody: text, RequestConditions: &models.RequestConditions{Expression: &expr}}
	}
	store := &expressionTestStore{stateSettingsTestStore: &stateSettingsTestStore{expression: "{{request.headers.Session}}", stateTestStore: &stateTestStore{testStore: &testStore{}, state: stateTable{{"one", "abc"}: "10"}}}}
	store.stubs = []models.RestStub{
		rule(1, "{{eq (state request.path.sku) 'disabled'}}", "disabled"),
		rule(2, "{{and (eq (size (listState request.headers.Session.first)) 1) (lte (math request.body '+' 0) (math (state request.path.sku context=request.headers.Session.first) '+' 0))}}", "available"),
		{ID: 3, Name: "fallback", Method: "POST", Path: "/items/{sku}", Type: "text", ResponseBody: "fallback"},
	}
	srv := New(nil, store, store, store, store)
	check := func(session string, status int, want string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/projects/1/items/abc", strings.NewReader("9"))
		req.Header.Set("Session", session)
		w := httptest.NewRecorder()
		srv.ServeStub(w, req)
		if w.Code != status || strings.TrimSpace(w.Body.String()) != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check("one", 200, "available")
	if store.reads != 1 || store.lists != 1 {
		t.Fatal(store.reads, store.lists)
	}
	check("two", 200, "fallback")
	store.state[[2]string{"one", "abc"}] = "5"
	check("one", 200, "fallback")
	store.fail = true
	check("one", 500, "failed to select response scenario")
}

func TestExpressionStateBoundsAndMissingEntries(t *testing.T) {
	store := &expressionTestStore{stateSettingsTestStore: &stateSettingsTestStore{stateTestStore: &stateTestStore{}}}
	s := expressionState{store: store, project: 1, ctx: context.Background()}
	for i := 0; i < 100; i++ {
		for range 2 {
			if v, err := s.lookup("group", strconv.Itoa(i)); v != nil || err != nil {
				t.Fatal(v, err)
			}
		}
	}
	if _, err := s.lookup("group", "extra"); err == nil || store.reads != 100 {
		t.Fatal(store.reads, err)
	}
	if _, err := s.list("group", 1024); err == nil || store.lists != 0 {
		t.Fatal(store.lists, err)
	}
}

func TestExpressionStateStopsAfterOversizedRead(t *testing.T) {
	store := &expressionTestStore{stateSettingsTestStore: &stateSettingsTestStore{stateTestStore: &stateTestStore{state: stateTable{{"group", "key"}: "too much"}}}}
	s := expressionState{store: store, ctx: context.Background(), bytes: maxTemplateOutput - 1}
	for range 3 {
		if _, err := s.lookup("group", "key"); err == nil || s.err == nil {
			t.Fatal("expected an error")
		}
	}
	if store.reads != 1 {
		t.Fatal(store.reads)
	}
}
