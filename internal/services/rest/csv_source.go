package rest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type csvReader interface {
	CSVContents(context.Context, int, string) (string, error)
}

type csvSourceStore interface {
	csvReader
	ListCSVSources(context.Context, int) ([]models.CSVSourceInfo, error)
	SaveCSVSource(context.Context, int, models.CSVSourceInfo, string, bool) (bool, error)
	DeleteCSVSource(context.Context, int, string) error
}

func (s *Rest) ManageCSVSources(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	vars := mux.Vars(r)
	project, err := strconv.Atoi(vars["project_id"])
	name, individual := vars["name"]
	if err != nil || project < 1 || (individual && !models.ValidCSVSourceName(name)) {
		http.Error(w, "invalid project or CSV source name", http.StatusBadRequest)
		return
	}
	store, ok := s.stubProvider.(csvSourceStore)
	if !ok {
		http.Error(w, "CSV storage unavailable", http.StatusInternalServerError)
		return
	}
	switch r.Method {
	case http.MethodGet:
		if !individual {
			list, err := store.ListCSVSources(r.Context(), project)
			if err != nil {
				http.Error(w, "failed to list CSV sources", 500)
				return
			}
			writeJSON(w, list)
			return
		}
		var contents string
		contents, err = store.CSVContents(r.Context(), project, name)
		if err == nil {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
			_, _ = io.WriteString(w, contents)
			return
		}
	case http.MethodPost, http.MethodPut:
		data, readErr := io.ReadAll(http.MaxBytesReader(w, r.Body, models.MaxCSVBytes))
		if readErr != nil {
			var size *http.MaxBytesError
			if errors.As(readErr, &size) {
				http.Error(w, "CSV exceeds 2 MiB", 413)
			} else {
				http.Error(w, "could not read CSV", 400)
			}
			return
		}
		contents := string(data)
		table, parseErr := models.ParseCSVTable(contents)
		if parseErr != nil {
			http.Error(w, parseErr.Error(), 400)
			return
		}
		info := models.CSVSourceInfo{Name: name, Columns: table.Columns, RowCount: len(table.Rows)}
		replace := r.Method == http.MethodPut
		var saved bool
		saved, err = store.SaveCSVSource(r.Context(), project, info, contents, replace)
		if err == nil {
			if !saved {
				if replace {
					http.NotFound(w, r)
				} else {
					http.Error(w, "CSV source already exists", 409)
				}
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if !replace {
				w.WriteHeader(http.StatusCreated)
			}
			writeJSON(w, info)
			return
		}
	case http.MethodDelete:
		err = store.DeleteCSVSource(r.Context(), project, name)
		if err == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	default:
		http.Error(w, "unsupported method", http.StatusMethodNotAllowed)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, "CSV storage operation failed", http.StatusInternalServerError)
}
