package rest

import (
	"context"
	"errors"
	"net/http"

	"SuperStub/internal/storage"
)

type mappingResetter interface {
	ResetMappings(context.Context, int) error
}

func mappingSetResult(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, storage.ErrAppNotFound):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "mapping changes conflict with current project settings or routes", 409)
	case err != nil:
		http.Error(w, "cannot apply mapping changes", 500)
	default:
		w.WriteHeader(200)
	}
}

func (s *Rest) ResetMappings(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok || !emptyMappingRequest(w, r) {
		return
	}
	store, ok := s.stubUpdater.(mappingResetter)
	if !ok {
		http.Error(w, "mapping reset unavailable", 500)
		return
	}
	mappingSetResult(w, r, store.ResetMappings(r.Context(), project))
}

type mappingPersister interface {
	SaveMappings(context.Context, int) error
}

func (s *Rest) SaveMappings(w http.ResponseWriter, r *http.Request) {
	project, _, ok := mappingTarget(w, r)
	if !ok || !emptyMappingRequest(w, r) {
		return
	}
	store, ok := s.stubUpdater.(mappingPersister)
	if !ok {
		http.Error(w, "mapping persistence unavailable", 500)
		return
	}
	mappingSetResult(w, r, store.SaveMappings(r.Context(), project))
}
