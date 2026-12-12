package rest

import (
	"context"
	"database/sql"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type restoreTestStore struct {
	testStore
	err   error
	calls int
}

func (s *restoreTestStore) RestoreVersionAsset(_ context.Context, p int, v int64, r models.VersionRestore) (int64, error) {
	s.calls++
	if r.Scope == "project" && p == 9 && v == 7 && r.Head == 9007199254740993 && r.Asset == "" && r.Key == "" && r.Compare == "" && r.Side == "" {
		return r.Head + 1, s.err
	}
	if p != 9 || v != 7 || r.Head != 9007199254740993 || r.Compare != "latest" || r.Side != "before" ||
		(r.Asset == "rest_stub" && r.Key != "8") || (r.Asset == "rate_limit" && r.Key != "daily budget") ||
		(r.Asset != "rest_stub" && r.Asset != "rate_limit" && r.Key != "project") {
		return 0, sql.ErrNoRows
	}
	return r.Head + 1, s.err
}

func TestRestoreVersionHTTP(t *testing.T) {
	store := new(restoreTestStore)
	s := New(nil, store, store, store, store)
	valid := `{"head":"9007199254740993","asset":"rest_stub","key":"8","side":"before","compare":"latest"}`
	call := func(body string) *httptest.ResponseRecorder {
		r := mux.SetURLVars(httptest.NewRequest("POST", "/restore", strings.NewReader(body)), map[string]string{"project_id": "9", "version_id": "7"})
		w := httptest.NewRecorder()
		s.RestoreVersion(w, r)
		return w
	}
	if w := call(valid); w.Code != 200 || !strings.Contains(w.Body.String(), `"head":"9007199254740994"`) {
		t.Fatal(w)
	}
	for _, bad := range []string{valid + "{}", strings.Replace(valid, "before", "both", 1), strings.Replace(valid, "latest", "other", 1), strings.Replace(valid, "rest_stub", "graphql", 1), strings.Replace(valid, `"8"`, `"00"`, 1), strings.Replace(valid, `"head"`, `"snapshot"`, 1)} {
		if w := call(bad); w.Code != 400 || store.calls != 1 {
			t.Fatal(bad, w)
		}
	}
	for err, status := range map[error]int{sql.ErrNoRows: 404, storage.ErrConflict: 409} {
		store.err = err
		if w := call(valid); w.Code != status {
			t.Fatal(w)
		}
	}
	store.err = nil
	if w := call(`{"scope":"project","head":"9007199254740993"}`); w.Code != 200 {
		t.Fatal(w)
	}
	for _, bad := range []string{`{"scope":"project","head":"7","side":"before"}`, `{"scope":"project","head":"7","asset":"grpc_stub"}`, `{"scope":"other","head":"7"}`, `{"head":"7"}`} {
		if w := call(bad); w.Code != 400 {
			t.Fatal(bad, w)
		}
	}
	rate := strings.Replace(valid, "rest_stub", "rate_limit", 1)
	if w := call(strings.Replace(rate, `"8"`, `"daily budget"`, 1)); w.Code != 200 {
		t.Fatal(w)
	}
	if w := call(strings.Replace(rate, `"8"`, `" daily budget"`, 1)); w.Code != 400 {
		t.Fatal(w)
	}
	for _, asset := range []string{"chaos", "delay", "journal_settings", "graphql", "openapi"} {
		body := strings.Replace(valid, "rest_stub", asset, 1)
		if w := call(body); w.Code != 400 {
			t.Fatal(asset, w)
		}
		if w := call(strings.Replace(body, `"8"`, `"project"`, 1)); w.Code != 200 {
			t.Fatal(asset, w)
		}
	}
}
