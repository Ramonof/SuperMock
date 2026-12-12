package rest

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type versionReader interface {
	ProjectVersions(context.Context, int, int64, int) ([]models.ProjectVersion, error)
	ProjectVersionDiff(context.Context, int, int64, bool, string, string) (models.VersionDiff, error)
}

func (s *Rest) GetProjectVersions(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(versionReader)
	if !ok {
		http.Error(w, "version storage unavailable", 500)
		return
	}
	q := r.URL.Query()
	w.Header().Set("Cache-Control", "no-store")
	if raw, detail := vars["version_id"]; detail {
		version, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || version < 1 || (q.Get("compare") != "" && q.Get("compare") != "latest") ||
			(q.Get("asset") == "") != (q.Get("key") == "") {
			http.Error(w, "invalid version, comparison or asset selector", 400)
			return
		}
		result, err := store.ProjectVersionDiff(r.Context(), project, version, q.Get("compare") == "latest", q.Get("asset"), q.Get("key"))
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "could not read version", 500)
			return
		}
		writeJSON(w, result)
		return
	}
	limit := 50
	var before int64
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			http.Error(w, "invalid limit", 400)
			return
		}
	}
	if q.Has("before") {
		before, err = strconv.ParseInt(q.Get("before"), 10, 64)
		if err != nil || before < 1 {
			http.Error(w, "invalid version cursor", 400)
			return
		}
	}
	items, err := store.ProjectVersions(r.Context(), project, before, limit+1)
	if err != nil {
		http.Error(w, "could not read versions", 500)
		return
	}
	page := struct {
		Versions []models.ProjectVersion `json:"versions"`
		Next     string                  `json:"next_before,omitempty"`
	}{Versions: items}
	if len(items) > limit {
		page.Versions = items[:limit]
		page.Next = strconv.FormatInt(items[limit-1].ID, 10)
	}
	writeJSON(w, page)
}
