package rest

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type versionTestStore struct {
	testStore
	project, limit int
	before         int64
	latest         bool
}

func (s *versionTestStore) ProjectVersions(_ context.Context, p int, b int64, l int) ([]models.ProjectVersion, error) {
	s.project, s.before, s.limit = p, b, l
	return []models.ProjectVersion{{ID: 9007199254740993}, {ID: 4}}, nil
}
func (s *versionTestStore) ProjectVersionDiff(_ context.Context, p int, id int64, latest bool, asset, key string) (models.VersionDiff, error) {
	s.latest = latest
	if p != 7 || id != 5 || asset != "rest_stub" || key != "3" {
		return models.VersionDiff{}, sql.ErrNoRows
	}
	return models.VersionDiff{Head: 8}, nil
}

func TestVersionHistoryHTTP(t *testing.T) {
	store := new(versionTestStore)
	s := New(nil, store, store, store, store)
	call := func(id, query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		vars := map[string]string{"project_id": "7"}
		if id != "" {
			vars["version_id"] = id
		}
		r := mux.SetURLVars(httptest.NewRequest("GET", "/versions"+query, nil), vars)
		s.GetProjectVersions(w, r)
		return w
	}
	w := call("", "?before=9007199254740995&limit=1")
	if w.Code != 200 || store.project != 7 || store.before != 9007199254740995 || store.limit != 2 || !strings.Contains(w.Body.String(), `"next_before":"9007199254740993"`) {
		t.Fatal(w)
	}
	w = call("5", "?compare=latest&asset=rest_stub&key=3")
	if w.Code != 200 || !store.latest || !strings.Contains(w.Body.String(), `"head":"8"`) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(w)
	}
	for _, tc := range []struct {
		id, q  string
		status int
	}{{"", "?limit=0", 400}, {"", "?before=bad", 400}, {"0", "", 400}, {"5", "?compare=other", 400}, {"5", "?key=3", 400}, {"9", "", 404}} {
		if w := call(tc.id, tc.q); w.Code != tc.status {
			t.Fatal(tc, w)
		}
	}
}
