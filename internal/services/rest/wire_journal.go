package rest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"unicode/utf8"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

const requestsPath = "/{scope:projects|mock-apis}/{project_id}/requests"

func (s *Rest) registerWireJournal(api *mux.Router, auth utils.ProjectAuthorizer) {
	api.Handle(requestsPath+"/remove-by-metadata", utils.ProjectAccess(auth, http.HandlerFunc(s.RemoveRequestsByMetadata))).Methods("POST", "OPTIONS")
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
