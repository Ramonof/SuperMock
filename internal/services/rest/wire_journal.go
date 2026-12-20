package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const requestsPath = "/{scope:projects|mock-apis}/{project_id}/requests"

func (s *Rest) registerWireJournal(api *mux.Router, auth utils.ProjectAuthorizer) {
	api.Handle(requestsPath+"/remove-by-metadata", utils.ProjectAccess(auth, http.HandlerFunc(s.RemoveRequestsByMetadata))).Methods("POST", "OPTIONS")
	api.Handle(requestsPath+"/reset", utils.ProjectAccess(auth, http.HandlerFunc(s.clearWireRequests))).Methods("POST", "OPTIONS")
	api.Handle(requestsPath+"/unmatched", utils.ProjectAccess(auth, http.HandlerFunc(s.unmatchedWireRequests))).Methods("GET", "OPTIONS")
	api.Handle(requestsPath, utils.ProjectAccess(auth, http.HandlerFunc(s.listWireRequests))).Methods("GET", "OPTIONS")
	api.Handle(requestsPath+"/{request_id}", utils.ProjectAccess(auth, http.HandlerFunc(s.getWireRequest))).Methods("GET", "OPTIONS")
	api.Handle(requestsPath+"/{request_id}", utils.ProjectAccess(auth, http.HandlerFunc(s.deleteWireRequest))).Methods("DELETE")
	api.Handle(requestsPath+"/find", utils.ProjectReadAccess(auth, http.HandlerFunc(s.findWireRequests))).Methods("POST", "OPTIONS")
	api.Handle(requestsPath+"/remove", utils.ProjectAccess(auth, http.HandlerFunc(s.removeWireRequests))).Methods("POST", "OPTIONS")
	api.Handle(requestsPath, utils.ProjectAccess(auth, http.HandlerFunc(s.clearWireRequests))).Methods("DELETE")
	api.Handle(requestsPath+"/count", utils.ProjectReadAccess(auth, http.HandlerFunc(s.countWireRequests))).Methods("POST", "OPTIONS")
}

func (s *Rest) wireCriteria(w http.ResponseWriter, r *http.Request) (models.RequestLogFilter, bool) {
	var empty models.RequestLogFilter
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return empty, false
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	var limit *http.MaxBytesError
	if errors.As(err, &limit) {
		http.Error(w, "request criteria exceed 1 MiB", 413)
		return empty, false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err != nil || r.URL.RawQuery != "" || !utf8.Valid(raw) || !json.Valid(raw) || !uniquePattern(dec, 0) {
		http.Error(w, "expected one JSON object with unique request criteria", 400)
		return empty, false
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	r.ContentLength = int64(len(raw))
	opts, err := s.requestJournalOptions(w, r, true)
	if errors.Is(err, errJournalDatabaseAccess) {
		http.Error(w, err.Error(), 403)
		return empty, false
	}
	if err != nil {
		http.Error(w, "invalid request criteria", 400)
		return empty, false
	}
	filter := opts.filter
	// The path is always recorded. Full URL matchers still require explicit URL capture.
	if rules := filter.Rules; rules != nil && rules.URL != nil && (rules.URL.PathMatches != "" || rules.URL.PathTemplate != nil) {
		filter.Custom = &journalRoute{urlPath: rules.URL, next: filter.Custom}
		rules.URL = nil
	}
	filter.Protocol = "http"
	return filter, true
}

func (s *Rest) countWireRequests(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.wireCriteria(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(journalReader)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	count, err := store.CountRestRequests(r.Context(), mux.Vars(r)["project_id"], filter)
	if err != nil {
		http.Error(w, "could not count requests", 500)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]int64{"count": count})
}

type wireJournalLister interface {
	ListWireRequests(context.Context, string, *time.Time, int, func(models.WireJournalEntry) error) (int64, error)
}

func wireEvent(row models.WireJournalEntry) map[string]any {
	request := loggedRequest(row.RestRequestLog, row.LoggedAt)
	delete(request, "id")
	request["loggedDateString"] = row.LoggedAt.UTC().Format(time.RFC3339Nano)
	definition := map[string]any{"status": row.Status, "fromConfiguredStub": row.Matched, "transformers": []string{}, "transformerParameters": map[string]any{}}
	if response := row.Response; response != nil {
		if len(response.Headers) > 0 {
			definition["headers"] = responseHeaders(response.Headers)
		}
		if binaryResponse(response.Headers, response.Body) {
			definition["base64Body"] = response.Body
		} else {
			definition["body"] = string(response.Body)
		}
	}
	return map[string]any{"id": row.UUID, "request": request, "responseDefinition": definition}
}

func (s *Rest) listWireRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	var limit int
	var since *time.Time
	for name, values := range params {
		if err != nil || len(values) != 1 {
			http.Error(w, "invalid journal parameters", 400)
			return
		}
		switch name {
		case "limit":
			limit, err = strconv.Atoi(values[0])
			if err != nil || limit < 1 {
				http.Error(w, "limit must be a positive integer", 400)
				return
			}
		case "since":
			instant, e := time.Parse(time.RFC3339Nano, values[0])
			if e != nil {
				http.Error(w, "since must be an RFC 3339 timestamp", 400)
				return
			}
			since = &instant
		default:
			http.Error(w, "unknown journal parameter", 400)
			return
		}
	}
	if err != nil {
		http.Error(w, "invalid journal parameters", 400)
		return
	}
	store, ok := s.stubProvider.(wireJournalLister)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	var total int64
	writeJournalArray(w, &total, func(emit func(any) error) error {
		total, err = store.ListWireRequests(r.Context(), mux.Vars(r)["project_id"], since, limit, func(entry models.WireJournalEntry) error {
			return emit(wireEvent(entry))
		})
		return err
	})
}

type wireJournalReader interface {
	GetWireRequest(context.Context, string, string) (*models.WireJournalEntry, error)
}

func wireRequestID(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return "", false
	}
	raw := mux.Vars(r)["request_id"]
	id, err := uuid.Parse(raw)
	if err != nil || len(raw) != 36 || r.URL.RawQuery != "" {
		http.Error(w, "expected a request UUID without query parameters", 400)
		return "", false
	}
	return id.String(), true
}

func (s *Rest) getWireRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := wireRequestID(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(wireJournalReader)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	row, err := store.GetWireRequest(r.Context(), mux.Vars(r)["project_id"], id)
	if err != nil {
		http.Error(w, "could not read request", 500)
		return
	}
	if row == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, wireEvent(*row))
}

type wireJournalDeleter interface {
	DeleteWireRequest(context.Context, string, string) (bool, error)
}

func (s *Rest) deleteWireRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := wireRequestID(w, r)
	if !ok || !emptyWireRequest(w, r) {
		return
	}
	store, ok := s.stubProvider.(wireJournalDeleter)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	deleted, err := store.DeleteWireRequest(r.Context(), mux.Vars(r)["project_id"], id)
	if err != nil {
		http.Error(w, "could not delete request", 500)
		return
	}
	if !deleted {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(200)
}

type wireJournalFinder interface {
	RemoveWireRequests(context.Context, string, models.RequestLogFilter, func(models.WireJournalEntry) error) error
	FindWireRequests(context.Context, string, models.RequestLogFilter, func(models.WireJournalEntry) error) error
}

func (s *Rest) findWireRequests(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.wireCriteria(w, r)
	if !ok {
		return
	}
	s.matchingWireRequests(w, r, filter, false)
}

func (s *Rest) matchingWireRequests(w http.ResponseWriter, r *http.Request, filter models.RequestLogFilter, remove bool) {
	store, ok := s.stubProvider.(wireJournalFinder)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	run := store.FindWireRequests
	if remove {
		run = store.RemoveWireRequests
	}
	writeJournalArray(w, nil, func(emit func(any) error) error {
		return run(r.Context(), mux.Vars(r)["project_id"], filter, func(row models.WireJournalEntry) error {
			request := loggedRequest(row.RestRequestLog, row.LoggedAt)
			request["id"] = row.UUID
			return emit(request)
		})
	})
}

func (s *Rest) unmatchedWireRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.URL.RawQuery != "" {
		http.Error(w, "unexpected journal parameters", 400)
		return
	}
	matched := false
	s.matchingWireRequests(w, r, models.RequestLogFilter{Protocol: "http", Matched: &matched}, false)
}

func (s *Rest) removeWireRequests(w http.ResponseWriter, r *http.Request) {
	filter, ok := s.wireCriteria(w, r)
	if !ok {
		return
	}
	if filter == (models.RequestLogFilter{Protocol: "http"}) {
		http.Error(w, "use DELETE /requests to clear the journal", 400)
		return
	}
	s.matchingWireRequests(w, r, filter, true)
}

func (s *Rest) clearWireRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if !emptyWireRequest(w, r) {
		return
	}
	store, ok := s.stubProvider.(filteredJournalDeleter)
	if !ok {
		http.Error(w, "request logging unavailable", 500)
		return
	}
	if _, err := store.DeleteFilteredRestRequests(r.Context(), mux.Vars(r)["project_id"], models.RequestLogFilter{Protocol: "http"}); err != nil {
		http.Error(w, "could not clear HTTP journal", 500)
		return
	}
	w.WriteHeader(200)
}
