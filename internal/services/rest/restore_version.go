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
	RestoreVersionAsset(context.Context, int, int64, models.VersionRestore) (int64, error)
}

func validRestoreKey(asset, key string) bool {
	switch asset {
	case "chaos", "delay", "journal_settings", "state_settings", "graphql", "openapi":
		return key == "project"
	case "rest_stub", "grpc_stub", "grpc_proto", "grpc_descriptor":
		id, err := strconv.ParseInt(key, 10, 32)
		return err == nil && id > 0 && strconv.FormatInt(id, 10) == key
	case "rate_limit":
		return models.ValidRateLimitName(key)
	default:
		return false
	}
}

func validVersionRestore(req models.VersionRestore) bool {
	if req.Scope == "project" {
		return req.Asset == "" && req.Key == "" && req.Side == "" && req.Compare == ""
	}
	return req.Scope == "" && validRestoreKey(req.Asset, req.Key) && (req.Side == "before" || req.Side == "after") && (req.Compare == "" || req.Compare == "latest")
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
		!validVersionRestore(req) {
		http.Error(w, "invalid version restore request", http.StatusBadRequest)
		return
	}
	store, ok := s.stubProvider.(versionRestorer)
	if !ok {
		http.Error(w, "version storage unavailable", http.StatusInternalServerError)
		return
	}
	head, err := store.RestoreVersionAsset(r.Context(), project, version, req)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "the project changed or the selected state conflicts with its current configuration", http.StatusConflict)
	case err != nil:
		http.Error(w, "could not restore versioned asset", http.StatusInternalServerError)
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]string{"head": strconv.FormatInt(head, 10)})
	}
}
