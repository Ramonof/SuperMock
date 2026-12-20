package rest

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type generationRevisionStore struct{ subgraphStore }

func (s *generationRevisionStore) PutGraphQLGenerationAtRevision(_ context.Context, _ int, settings string, revision *int64) error {
	if revision != nil && s.current.Revision != *revision {
		return storage.ErrConflict
	}
	s.current.Generation = settings
	s.current.Revision++
	return nil
}

func TestGraphQLGenerationRevision(t *testing.T) {
	store := &generationRevisionStore{}
	store.current.Revision = 9007199254740993
	store.current.Generation = `{"listSize":2}`
	service := New(nil, store, store, store, store)
	request := func(method, view string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		r := mux.SetURLVars(httptest.NewRequest(method, "/api/v1/projects/1/graphql-schema?view="+view, strings.NewReader(`{"listSize":4}`)), map[string]string{"project_id": "1"})
		service.ManageGraphQLSchema(w, r)
		if w.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, view, w.Code, w.Body, want)
		}
		return w
	}
	w := request("GET", "generation-configuration", 200)
	var result struct {
		Revision string
		Settings struct{ ListSize int }
	}
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Revision != "9007199254740993" || result.Settings.ListSize != 2 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w.Body)
	}
	if got := request("GET", "generation", 200).Body.String(); got != store.current.Generation {
		t.Fatal(got)
	}
	request("PUT", "generation-configuration", 405)
	for _, bad := range []string{"0", "-1", "1&revision=1", "abc"} {
		request("PUT", "generation&revision="+bad, 400)
	}
	request("GET", "generation&revision=1", 400)
	request("DELETE", "generation&revision=1", 400)
	request("PUT", "generation&revision="+result.Revision, 204)
	request("PUT", "generation&revision="+result.Revision, 409)
	if store.current.Revision != 9007199254740994 {
		t.Fatal(store.current)
	}
	request("PUT", "generation", 204)
}
