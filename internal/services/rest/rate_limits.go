package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type rateLimitStore interface {
	RateLimits(context.Context, int) (models.RateLimits, error)
	ReplaceRateLimits(context.Context, int, models.RateLimits) error
	RateLimit(context.Context, int, string) (models.NamedRateLimit, error)
	CreateRateLimit(context.Context, int, models.NamedRateLimit) error
	UpdateRateLimit(context.Context, int, models.NamedRateLimit) error
	DeleteRateLimit(context.Context, int, string) error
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
	name, single := mux.Vars(r)["name"]
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		http.Error(w, "invalid rate limit query", 400)
		return
	}
	if values, byQuery := query["id"]; byQuery {
		if single || len(values) != 1 {
			http.Error(w, "expected one rate limit id", 400)
			return
		}
		name, single = values[0], true
	}
	if single && !models.ValidRateLimitName(name) {
		http.Error(w, "invalid rate limit id", 400)
		return
	}
	if single || r.Method == http.MethodPost {
		manageNamedRateLimit(w, r, store, project, name)
		return
	}
	var settings models.RateLimits
	switch r.Method {
	case http.MethodGet:
		settings, err = store.RateLimits(r.Context(), project)
	case http.MethodPut:
		if !decodeRateLimitBody(w, r, &settings) {
			http.Error(w, "expected a single rate limits document", 400)
			return
		}
		if err := settings.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		err = store.ReplaceRateLimits(r.Context(), project, settings)
	default:
		w.Header().Set("Allow", "GET, POST, PUT, OPTIONS")
		http.Error(w, "unsupported method", 405)
		return
	}
	if !rateLimitStorageError(w, r, err) {
		writeJSON(w, settings)
	}
}

func decodeRateLimitBody(w http.ResponseWriter, r *http.Request, target any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(target) == nil && dec.Decode(new(any)) == io.EOF
}

func rateLimitStorageError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, storage.ErrConflict):
		http.Error(w, "rate limit already exists", 409)
	default:
		http.Error(w, "could not access rate limits", 500)
	}
	return true
}

func manageNamedRateLimit(w http.ResponseWriter, r *http.Request, store rateLimitStore, project int, name string) {
	var limit models.NamedRateLimit
	var err error
	switch r.Method {
	case http.MethodGet:
		limit, err = store.RateLimit(r.Context(), project, name)
	case http.MethodDelete:
		if !rateLimitStorageError(w, r, store.DeleteRateLimit(r.Context(), project, name)) {
			w.WriteHeader(http.StatusNoContent)
		}
		return
	case http.MethodPost, http.MethodPut:
		if r.Method == http.MethodPost && name != "" {
			w.Header().Set("Allow", "GET, PUT, DELETE, OPTIONS")
			http.Error(w, "use POST on the collection", 405)
			return
		}
		var body struct {
			Limit *models.NamedRateLimit `json:"rateLimit"`
		}
		if !decodeRateLimitBody(w, r, &body) || body.Limit == nil {
			http.Error(w, "expected a rateLimit object", 400)
			return
		}
		limit = *body.Limit
		if name != "" && limit.ID == "" {
			limit.ID = name
		}
		if name != "" && limit.ID != name {
			http.Error(w, "rate limit id cannot change", 400)
			return
		}
		if err := limit.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		if r.Method == http.MethodPost {
			err = store.CreateRateLimit(r.Context(), project, limit)
		} else {
			err = store.UpdateRateLimit(r.Context(), project, limit)
		}
	default:
		w.Header().Set("Allow", "GET, PUT, DELETE, OPTIONS")
		http.Error(w, "unsupported method", 405)
		return
	}
	if rateLimitStorageError(w, r, err) {
		return
	}
	base := "/api/v1/projects/" + strconv.Itoa(project) + "/rate-limits"
	self := base + "/" + url.PathEscape(limit.ID)
	if strings.Contains(limit.ID, "/") || limit.ID == "." || limit.ID == ".." {
		// Use the native query form when mux would clean or split the path.
		self = base + "?id=" + url.QueryEscape(limit.ID)
	} else if mux.Vars(r)["scope"] == "mock-apis" {
		self = "/api/v1/mock-apis/" + strconv.Itoa(project) + "/settings/rateLimits/" + url.PathEscape(limit.ID)
	}
	if r.Method == http.MethodPost {
		w.Header().Set("Location", self)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, map[string]any{"rateLimit": limit, "links": map[string]string{"self": self}})
}

func (s *Rest) serveRateLimited(w http.ResponseWriter, r *http.Request, project int, path string, stubID, retry int, issues models.ValidationIssues) {
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
	if logger, ok := s.journalLogger(r); ok {
		_ = logger.RecordRestRequest(r.Context(), models.RestRequestLog{ProjectID: project, Method: r.Method, Path: path, StubID: &stubID, Matched: true, Status: http.StatusTooManyRequests, ValidationIssues: issues})
	}
}
