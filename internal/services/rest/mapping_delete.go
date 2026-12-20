package rest

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"SuperStub/internal/storage"
)

type mappingDeleter interface {
	DeleteMapping(context.Context, int, string) error
}

func emptyMappingRequest(w http.ResponseWriter, r *http.Request) bool {
	// A body or query might express a filter. Never silently ignore it.
	if r.URL.RawQuery == "" {
		if n, err := io.CopyN(io.Discard, r.Body, 1); n == 0 && err == io.EOF {
			return true
		}
	}
	http.Error(w, "this operation does not accept filters or a request body", 400)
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
	if !ok || !emptyMappingRequest(w, r) {
		return
	}
	store, ok := s.stubDeleter.(mappingDeleter)
	if !ok {
		http.Error(w, "mapping removal unavailable", 500)
		return
	}
	mappingDeletionResult(w, r, store.DeleteMapping(r.Context(), project, key))
}

type mappingBatchDeleter interface {
	RemoveMappings(context.Context, int, []string) error
}

// Accept only the documented {"mappings":[{"id":"..."}]} shape. A typo
// must never turn a filtered operation into a broader delete.
func removalKeys(raw []byte) ([]string, bool) {
	var input map[string][]map[string]string
	if !utf8.Valid(raw) || !uniquePattern(json.NewDecoder(bytes.NewReader(raw)), 0) || json.Unmarshal(raw, &input) != nil || len(input) != 1 || len(input["mappings"]) == 0 {
		return nil, false
	}
	keys := make([]string, 0, len(input["mappings"]))
	seen := make(map[string]bool)
	for _, item := range input["mappings"] {
		key, ok := mappingKey(item["id"])
		if len(item) != 1 || !ok || seen[key] {
			return nil, false
		}
		seen[key] = true
		keys = append(keys, key)
	}
	return keys, true
}

func (s *Rest) RemoveMappings(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected query parameters", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "mapping list exceeds 1 MiB", 413)
		} else {
			http.Error(w, "cannot read mapping list", 400)
		}
		return
	}
	keys, ok := removalKeys(data)
	if !ok {
		http.Error(w, "expected a non-empty mappings array of distinct IDs", 400)
		return
	}
	store, ok := s.stubDeleter.(mappingBatchDeleter)
	if !ok {
		http.Error(w, "mapping removal unavailable", 500)
		return
	}
	mappingDeletionResult(w, r, store.RemoveMappings(r.Context(), project, keys))
}

type mappingClearer interface {
	DeleteAllMappings(context.Context, int) error
}

func (s *Rest) DeleteAllMappings(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok || !emptyMappingRequest(w, r) {
		return
	}
	store, ok := s.stubDeleter.(mappingClearer)
	if !ok {
		http.Error(w, "mapping removal unavailable", 500)
		return
	}
	mappingDeletionResult(w, r, store.DeleteAllMappings(r.Context(), project))
}
