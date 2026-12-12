package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type stubAuditReader interface {
	ProjectAuditEvents(context.Context, int, int64, int, bool) ([]models.ProjectAuditEvent, error)
}

func (s *Rest) GetStubAuditEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	project, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || project < 1 {
		http.Error(w, "invalid project", http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	scope := q.Get("scope")
	if scope != "" && scope != "stub" && scope != "project" {
		http.Error(w, "scope must be stub or project", http.StatusBadRequest)
		return
	}
	switch q.Get("format") {
	case "ndjson":
		if q.Has("limit") || q.Has("before") {
			http.Error(w, "pagination is unavailable for a full export", http.StatusBadRequest)
			return
		}
		s.exportAudit(w, r, project, scope == "project")
		return
	case "", "json":
	default:
		http.Error(w, "format must be json or ndjson", http.StatusBadRequest)
		return
	}
	limit := 50
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			http.Error(w, "limit must be between 1 and 200", http.StatusBadRequest)
			return
		}
	}
	var before int64
	if q.Has("before") {
		before, err = strconv.ParseInt(q.Get("before"), 10, 64)
		if err != nil || before < 1 {
			http.Error(w, "invalid event cursor", http.StatusBadRequest)
			return
		}
	}
	store, ok := s.stubProvider.(stubAuditReader)
	if !ok {
		http.Error(w, "audit storage unavailable", http.StatusInternalServerError)
		return
	}
	events, err := store.ProjectAuditEvents(r.Context(), project, before, limit+1, scope == "project")
	if err != nil {
		http.Error(w, "could not read audit events", http.StatusInternalServerError)
		return
	}
	page := struct {
		Events []models.ProjectAuditEvent `json:"events"`
		Next   string                     `json:"next_before,omitempty"`
	}{Events: events}
	if len(events) > limit {
		page.Events = events[:limit]
		page.Next = strconv.FormatInt(events[limit-1].ID, 10)
	}
	writeJSON(w, page)
}

type projectAuditExporter interface {
	ExportProjectAudit(context.Context, int, bool, func(audit.ExportEvent) error) error
}

func (s *Rest) exportAudit(w http.ResponseWriter, r *http.Request, project int, includeResources bool) {
	store, ok := s.stubProvider.(projectAuditExporter)
	if !ok {
		http.Error(w, "audit storage unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="project-%d-audit.ndjson"`, project))
	w.Header().Set("Cache-Control", "no-store")
	encoder := json.NewEncoder(w)
	started := false
	err := store.ExportProjectAudit(r.Context(), project, includeResources, func(event audit.ExportEvent) error {
		started = true
		return encoder.Encode(event)
	})
	if err != nil {
		if started {
			// A truncated download must not be reported as successful.
			panic(http.ErrAbortHandler)
		}
		w.Header().Del("Content-Disposition")
		w.Header().Del("Content-Type")
		http.Error(w, "could not export audit events", http.StatusInternalServerError)
	}
}
