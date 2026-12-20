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
	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type databaseSourceStore interface {
	ListDatabaseSources(context.Context, int) ([]dbsource.Table, error)
	SaveDatabaseSource(context.Context, int, dbsource.Table, string) error
	DeleteDatabaseSource(context.Context, int, string) error
}

func previewSelection(driver, _ string) dbsource.Selection {
	if driver == "oracle" {
		return dbsource.Selection{Clause: " FETCH FIRST 10 ROWS ONLY"}
	}
	if driver == "sqlserver" {
		return dbsource.Selection{Clause: " ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY"}
	}
	return dbsource.Selection{Clause: " LIMIT 10"}
}

func (s *Rest) PreviewDatabaseSource(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	name := vars["name"]
	if err != nil || project < 1 || !models.ValidCSVSourceName(name) {
		http.Error(w, "invalid project or database source name", http.StatusBadRequest)
		return
	}
	owner := project
	if raw, shared := vars["owner_id"]; shared {
		owner, err = strconv.Atoi(raw)
		if err != nil || owner < 1 || owner == project {
			http.Error(w, "invalid shared database source owner", http.StatusBadRequest)
			return
		}
	}
	store, ok := s.stubProvider.(databaseTableReader)
	if !ok {
		http.Error(w, "database source storage unavailable", http.StatusInternalServerError)
		return
	}
	rows, err := store.SelectDatabaseRows(r.Context(), project, owner, name, previewSelection)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "Could not preview this source. Check the connection, schema, table name and read permissions.", http.StatusBadGateway)
		return
	}
	data, err := encodeDataRows(rows, models.MaxCSVBytes)
	if err != nil {
		http.Error(w, "Preview exceeds the response size limit.", http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(json.RawMessage(data))
}

func (s *Rest) ManageDatabaseSources(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	name, individual := vars["name"]
	if err != nil || project < 1 || individual && !models.ValidCSVSourceName(name) {
		http.Error(w, "invalid project or database source name", 400)
		return
	}
	store, ok := s.stubProvider.(databaseSourceStore)
	if !ok {
		http.Error(w, "database source storage unavailable", 500)
		return
	}
	var result any
	status := 200
	switch r.Method {
	case http.MethodGet:
		result, err = store.ListDatabaseSources(r.Context(), project)
	case http.MethodPost, http.MethodPut:
		var table dbsource.Table
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&table) != nil || dec.Decode(new(any)) != io.EOF || table.Name != "" && (!models.ValidCSVSourceName(table.Name) || r.Method == http.MethodPost && table.Name != name) {
			http.Error(w, "expected one table definition matching the source name", 400)
			return
		}
		if table.Name == "" {
			table.Name = name
		}
		table.Driver = "" // The connection determines the driver in the source catalog.
		if err := table.Validate(); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		var originalName string
		if r.Method == http.MethodPut {
			originalName = name
		}
		err = store.SaveDatabaseSource(r.Context(), project, table, originalName)
		result = table
		if r.Method == http.MethodPost {
			status = 201
		}
	case http.MethodDelete:
		err = store.DeleteDatabaseSource(r.Context(), project, name)
		status = 204
	default:
		w.WriteHeader(405)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, dbsource.ErrIdentifierLength):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, dbsource.ErrSourceExists), errors.Is(err, dbsource.ErrBindingConflict):
		http.Error(w, err.Error(), 409)
	case err != nil:
		http.Error(w, "database source operation failed", 500)
	case status == 204:
		w.WriteHeader(status)
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
