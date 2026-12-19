package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/directory"
	"github.com/gorilla/mux"
)

type databaseConnectionStore interface {
	DatabaseConnection(context.Context, string) (dbsource.Connection, error)
	DatabaseConnectionPage(context.Context, string, int, int) ([]dbsource.Connection, int, error)
	SaveDatabaseConnection(context.Context, string, dbsource.Input) (dbsource.Connection, error)
	PatchDatabaseConnection(context.Context, string, dbsource.Patch) (dbsource.Connection, error)
	DeleteDatabaseConnection(context.Context, string) error
}

func readConnection(w http.ResponseWriter, r *http.Request) (dbsource.Input, error) {
	var input dbsource.Input
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		return input, errors.New("expected a single database connection object")
	}
	return input, input.Config.Validate()
}

func (s *Rest) TestDatabaseConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	input, err := readConnection(w, r)
	if err != nil || input.Password == "" {
		http.Error(w, "provide full database connection settings including a password", 400)
		return
	}
	if err = input.Config.Test(r.Context(), input.Password); err != nil {
		http.Error(w, "database connection test failed", 422)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Rest) ManageDatabaseConnections(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id, individual := mux.Vars(r)["connection_id"]
	if individual && !dbsource.ValidID(id) {
		http.Error(w, "invalid connection ID", 400)
		return
	}
	store, ok := s.stubProvider.(databaseConnectionStore)
	if !ok {
		http.Error(w, "database connection storage unavailable", 500)
		return
	}
	var result any
	var err error
	status := http.StatusOK
	switch r.Method {
	case http.MethodGet:
		if individual {
			result, err = store.DatabaseConnection(r.Context(), id)
			break
		}
		page, parseErr := directory.Parse(r.URL)
		if parseErr != nil {
			http.Error(w, parseErr.Error(), 400)
			return
		}
		entries, total, readErr := store.DatabaseConnectionPage(r.Context(), page.Filter, page.Limit, page.Offset())
		err = readErr
		result = directory.Result(page, "databaseConnections", entries, total)
	case http.MethodPost, http.MethodPut:
		input, parseErr := readConnection(w, r)
		if parseErr != nil {
			http.Error(w, parseErr.Error(), 400)
			return
		}
		result, err = store.SaveDatabaseConnection(r.Context(), id, input)
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
	case http.MethodPatch:
		if !individual {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		patch, cloud, parseErr := readConnectionPatch(w, r)
		if parseErr != nil {
			http.Error(w, dbsource.ErrInvalidPatch.Error(), 400)
			return
		}
		connection, updateErr := store.PatchDatabaseConnection(r.Context(), id, patch)
		err = updateErr
		result = connection
		if cloud {
			result = cloudConnection(connection)
		}
	case http.MethodDelete:
		err = store.DeleteDatabaseConnection(r.Context(), id)
		status = http.StatusNoContent
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, dbsource.ErrPasswordRequired), errors.Is(err, dbsource.ErrInvalidPatch):
		http.Error(w, err.Error(), 400)
	case errors.Is(err, dbsource.ErrConnectionName), errors.Is(err, dbsource.ErrConnectionUsed):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, dbsource.ErrKey):
		http.Error(w, dbsource.ErrKey.Error(), 503)
	case err != nil:
		http.Error(w, "database connection operation failed", 500)
	case status == http.StatusNoContent:
		w.WriteHeader(status)
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
