package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type versionRestorer interface {
	RestoreRestVersion(context.Context, int, int64, models.VersionRestore) (int64, error)
}

func (s *Rest) RestoreVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, projectErr := strconv.Atoi(vars["project_id"])
	version, versionErr := strconv.ParseInt(vars["version_id"], 10, 64)
	var req models.VersionRestore
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if projectErr != nil || project < 1 || versionErr != nil || version < 1 ||
		decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || req.Head < 1 ||
		req.Asset != "rest_stub" || (req.Side != "before" && req.Side != "after") ||
		(req.Compare != "" && req.Compare != "latest") {
		http.Error(w, "invalid version restore request", http.StatusBadRequest)
		return
	}
	if key, err := strconv.ParseInt(req.Key, 10, 32); err != nil || key < 1 || strconv.FormatInt(key, 10) != req.Key {
		http.Error(w, "invalid stub ID", http.StatusBadRequest)
		return
	}
	store, ok := s.stubProvider.(versionRestorer)
	if !ok {
		http.Error(w, "version storage unavailable", http.StatusInternalServerError)
		return
	}
	head, err := store.RestoreRestVersion(r.Context(), project, version, req)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "the project changed or the stub conflicts with its current configuration", http.StatusConflict)
	case err != nil:
		http.Error(w, "could not restore stub", http.StatusInternalServerError)
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]string{"head": strconv.FormatInt(head, 10)})
	}
}
