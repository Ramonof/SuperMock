package rest

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

type mappingReader interface {
	MappingPage(context.Context, int, int, int) ([]models.RestStub, int, error)
	MappingByKey(context.Context, int, string) (models.RestStub, error)
}

func mappingKey(key string) (string, bool) {
	if len(key) == 36 {
		id, err := uuid.Parse(key)
		return id.String(), err == nil
	}
	id, err := strconv.ParseUint(key, 10, 31)
	return strconv.FormatUint(id, 10), err == nil && id != 0
}

func mappingTarget(w http.ResponseWriter, r *http.Request) (int, string, bool) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return 0, "", false
	}
	w.Header().Set("Cache-Control", "no-store")
	vars := mux.Vars(r)
	project, err := strconv.ParseUint(vars["project_id"], 10, 31)
	if err != nil || project == 0 {
		http.Error(w, "invalid project ID", 400)
		return 0, "", false
	}
	if raw, ok := vars["mapping_id"]; ok {
		key, valid := mappingKey(raw)
		if !valid || r.URL.RawQuery != "" {
			http.Error(w, "expected one mapping ID without query parameters", 400)
			return 0, "", false
		}
		return int(project), key, true
	}
	return int(project), "", true
}

func mappingPagination(raw string) (offset, limit int, ok bool) {
	query, err := url.ParseQuery(raw)
	if err != nil {
		return 0, 0, false
	}
	limit = -1
	for field, values := range query {
		if len(values) != 1 {
			return 0, 0, false
		}
		n, err := strconv.ParseUint(values[0], 10, 31)
		if err != nil {
			return 0, 0, false
		}
		switch field {
		case "limit":
			limit = int(n)
		case "offset":
			offset = int(n)
		default:
			return 0, 0, false
		}
	}
	return offset, limit, true
}

func identifiedMapping(r *http.Request, stub models.RestStub) (wireMapping, error) {
	m, err := mappingFromStub(stub)
	if err != nil {
		return wireMapping{}, err
	}
	persistent := !stub.MappingTemporary
	m.Persistent = &persistent
	m.ID = strconv.Itoa(stub.ID)
	if mux.Vars(r)["scope"] == "mock-apis" && stub.MappingUUID != "" {
		m.ID, m.UUID = stub.MappingUUID, stub.MappingUUID
	}
	if err := referenceRecordedFile(stub, m.Response); err != nil {
		return wireMapping{}, err
	}
	return m, nil
}

func (s *Rest) ReadMappings(w http.ResponseWriter, r *http.Request) {
	project, key, ok := mappingTarget(w, r)
	if !ok {
		return
	}
	store, ok := s.stubProvider.(mappingReader)
	if !ok {
		http.Error(w, "mapping storage unavailable", 500)
		return
	}
	if key != "" {
		stub, err := store.MappingByKey(r.Context(), project, key)
		if err != nil {
			mappingReadError(w, r, err)
			return
		}
		m, err := identifiedMapping(r, stub)
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		writeJSON(w, m)
		return
	}
	offset, limit, ok := mappingPagination(r.URL.RawQuery)
	if !ok {
		http.Error(w, "expected non-negative limit and offset", 400)
		return
	}
	stubs, total, err := store.MappingPage(r.Context(), project, offset, limit)
	if err != nil {
		mappingReadError(w, r, err)
		return
	}
	mappings := make([]wireMapping, 0, len(stubs))
	for _, stub := range stubs {
		if r.Context().Err() != nil {
			return
		}
		m, err := identifiedMapping(r, stub)
		if err != nil {
			http.Error(w, err.Error(), 422)
			return
		}
		mappings = append(mappings, m)
	}
	s.countMappingExport(r.Context())
	writeJSON(w, map[string]any{"mappings": mappings, "meta": map[string]int{"total": total}})
}

func mappingReadError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, "cannot read mappings", 500)
}

// Metrics must not prevent an otherwise valid export.
func (s *Rest) countMappingExport(ctx context.Context) {
	if counter, ok := s.stubProvider.(interface{ RecordMappingExport(context.Context) error }); ok {
		if err := counter.RecordMappingExport(ctx); err != nil {
			slog.Warn("could not record mapping export", "error", err)
		}
	}
}
