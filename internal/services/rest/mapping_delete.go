package rest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"

	"SuperStub/internal/storage"
)

type mappingDeleter interface {
	DeleteMapping(context.Context, int, string) error
}

func emptyMappingDelete(w http.ResponseWriter, r *http.Request) bool {
	// A body or query might express a filter. Never silently ignore it.
	if r.URL.RawQuery == "" {
		if n, err := io.CopyN(io.Discard, r.Body, 1); n == 0 && err == io.EOF {
			return true
		}
	}
	http.Error(w, "DELETE does not accept filters or a request body", 400)
	return false
}

func mappingDeletionResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case err != nil:
		http.Error(w, "could not delete mappings", 500)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

func (s *Rest) DeleteMapping(w http.ResponseWriter, r *http.Request) {
	project, key, ok := mappingTarget(w, r)
	if !ok || !emptyMappingDelete(w, r) {
		return
	}
	store, ok := s.stubDeleter.(mappingDeleter)
	if !ok {
		http.Error(w, "mapping removal unavailable", 500)
		return
	}
	mappingDeletionResult(w, r, store.DeleteMapping(r.Context(), project, key))
}
