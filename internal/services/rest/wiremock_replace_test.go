package rest

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type versionedWireStore struct {
	testStore
	writes int
}

func (s *versionedWireStore) ReplaceWireMappings(_ context.Context, project int, next []models.RestStub, check func([]models.RestStub) error) ([]models.RestStub, error) {
	if err := check(s.stubs); err != nil {
		return nil, err
	}
	s.stubs = next
	s.writes++
	return next, nil
}

func TestReplaceWireMappingsRequiresCurrentExport(t *testing.T) {
	store := &versionedWireStore{}
	svc := New(nil, store, store, store, store)
	vars := map[string]string{"project_id": "12"}
	tag := func() string {
		t.Helper()
		w := httptest.NewRecorder()
		svc.ExportWireMock(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), vars))
		if w.Code != 200 || w.Header().Get("ETag") == "" {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Header().Get("ETag")
	}
	put := func(match, data string, want int) {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest("PUT", "/", strings.NewReader(data)), vars)
		req.Header.Set("If-Match", match)
		w := httptest.NewRecorder()
		svc.ReplaceWireMock(w, req)
		if w.Code == 204 && w.Header().Get("X-SuperMock-Mappings-Version") != tag() {
			t.Fatal("wrong saved mappings version")
		}
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String(), want)
		}
	}
	initial := tag()
	const item = `{"name":"hello","request":{"method":"GET","urlPath":"/hello"},"response":{"body":"world"}}`
	const bundle = `{"mappings":[` + item + `]}`
	const empty = `{"mappings":[]}`
	put("", bundle, 428)
	put("*", bundle, 428)
	for _, invalid := range []string{item, `{"mappings":null}`, empty + empty, `{"mappings":[],"typo":1}`, `{"mappings":[{}]}`} {
		put(initial, invalid, 400)
	}
	put(initial, `{"mappings":[`+item+","+item+"]}", 409)
	put(initial, bundle, 204)
	if store.writes != 1 || store.stubs[0].ProjectId != 12 || store.stubs[0].ResponseBody != "world" {
		t.Fatal(store)
	}
	next := tag()
	if next == initial || tag() != next {
		t.Fatal("unstable version")
	}
	put(initial, empty, 412)
	if store.writes != 1 {
		t.Fatal("stale replacement applied")
	}
	put(next, empty, 204)
	if len(store.stubs) != 0 || tag() != initial {
		t.Fatal(store)
	}
	store.stubs = []models.RestStub{{Name: "unexportable", Method: "GET", Type: "text", Path: "/sequence", ResponseSequence: "[{}]"}}
	put(initial, bundle, 409)
}
