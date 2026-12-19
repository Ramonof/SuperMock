package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/openapigit"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type gitSettingsStore interface {
	OpenAPIGit(context.Context, int) (openapigit.Settings, error)
	SaveOpenAPIGit(context.Context, int, openapigit.Config, string) (openapigit.Settings, error)
	DeleteOpenAPIGit(context.Context, int, string) error
}

func (s *Rest) ManageOpenAPIGit(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "Invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(gitSettingsStore)
	if !ok {
		http.Error(w, "Git settings unavailable", 503)
		return
	}
	ctx := r.Context()
	revision := r.URL.Query().Get("revision")
	var result openapigit.Settings
	switch r.Method {
	case http.MethodGet:
		result, err = store.OpenAPIGit(ctx, project)
		if errors.Is(err, sql.ErrNoRows) {
			w.WriteHeader(204)
			return
		}
	case http.MethodDelete:
		err = store.DeleteOpenAPIGit(ctx, project, revision)
	case http.MethodPut:
		var input openapigit.Config
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "Expected repository, branch and file", 400)
			return
		}
		if err := input.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		result, err = store.SaveOpenAPIGit(ctx, project, input, revision)
	case http.MethodPost:
		result, err = store.OpenAPIGit(ctx, project)
		if err == nil && result.Revision != revision {
			err = storage.ErrConflict
		}
		if err == nil {
			err = openapigit.TestConnection(ctx, project, result)
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err != nil {
		gitOperationError(w, err)
		return
	}
	if r.Method == http.MethodPost || r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, result)
}

func gitOperationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.Error(w, "No Git settings for this project", 404)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "Settings changed. Reload the latest version.", 409)
	case errors.Is(err, openapigit.ErrHost), errors.Is(err, openapigit.ErrConnection):
		http.Error(w, err.Error(), 422)
	case errors.Is(err, dbsource.ErrKey), errors.Is(err, openapigit.ErrGit):
		http.Error(w, err.Error(), 503)
	default:
		http.Error(w, "Git operation failed", 500)
	}
}
