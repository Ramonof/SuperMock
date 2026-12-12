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
	"github.com/gorilla/mux"
)

type rateLimitStore interface {
	RateLimits(context.Context, int) (models.RateLimits, error)
	ReplaceRateLimits(context.Context, int, models.RateLimits) error
}

func (s *Rest) ManageRateLimits(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", 400)
		return
	}
	store, ok := s.stubProvider.(rateLimitStore)
	if !ok {
		http.Error(w, "rate limit storage unavailable", 500)
		return
	}
	var settings models.RateLimits
	switch r.Method {
	case http.MethodGet:
		settings, err = store.RateLimits(r.Context(), project)
	case http.MethodPut:
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&settings); err != nil || dec.Decode(new(any)) != io.EOF {
			http.Error(w, "expected a single rate limits document", 400)
			return
		}
		if err := settings.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = store.ReplaceRateLimits(r.Context(), project, settings)
	default:
		w.Header().Set("Allow", "GET, PUT, OPTIONS")
		http.Error(w, "unsupported method", 405)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
	} else if err != nil {
		http.Error(w, "could not access rate limits", 500)
	} else {
		writeJSON(w, settings)
	}
}

func (s *Rest) serveRateLimited(w http.ResponseWriter, r *http.Request, project int, path string, stubID, retry int, issues models.ValidationIssues) {
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
	if logger, ok := s.stubProvider.(requestLogger); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, StubID: &stubID, Matched: true, Status: http.StatusTooManyRequests, ValidationIssues: issues})
	}
}
