package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

type csvReader interface {
	CSVContents(context.Context, int, string) (models.CSVSourceData, error)
}

type csvSourceStore interface {
	csvReader
	ListCSVSources(context.Context, int) ([]models.CSVSourceInfo, error)
	SaveCSVSource(context.Context, int, string, models.CSVSourceChange, bool) (*models.CSVSourceInfo, error)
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
		var contents models.CSVSourceData
		contents, err = store.CSVContents(r.Context(), project, name)
		if err == nil {
			w.Header().Set("Content-Type", "text/csv; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
			_, _ = io.WriteString(w, contents.Contents)
			return
		}
	case http.MethodPost, http.MethodPut:
		change, readErr := readCSVChange(w, r)
		if readErr != nil {
			var size *http.MaxBytesError
			if errors.As(readErr, &size) {
				http.Error(w, "CSV upload exceeds size limit", 413)
			} else {
				http.Error(w, readErr.Error(), 400)
			}
			return
		}
		replace := r.Method == http.MethodPut
		var info *models.CSVSourceInfo
		info, err = store.SaveCSVSource(r.Context(), project, name, change, replace)
		if err == nil {
			if info == nil {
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
	if errors.Is(err, models.ErrCSVNameConflict) || errors.Is(err, models.ErrCSVBindingConflict) {
		http.Error(w, err.Error(), 409)
		return
	}
	if errors.Is(err, models.ErrInvalidCSVSource) {
		http.Error(w, err.Error(), 400)
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	http.Error(w, "CSV storage operation failed", http.StatusInternalServerError)
}

func readCSVChange(w http.ResponseWriter, r *http.Request) (models.CSVSourceChange, error) {
	var change models.CSVSourceChange
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, models.MaxCSVBytes))
		data := string(raw)
		change.Contents = &data
		return change, err
	}
	// A CSV byte can occupy six bytes when escaped inside a JSON string.
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*models.MaxCSVBytes+1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&change); err != nil {
		return change, err
	}
	if err := dec.Decode(new(json.RawMessage)); err != io.EOF {
		if err != nil {
			return change, err
		}
		return change, errors.New("expected a single CSV update")
	}
	if change.Name != nil && (!models.ValidCSVSourceName(*change.Name) || r.Method != http.MethodPut) {
		return change, errors.New("provide a valid new name when updating a CSV source")
	}
	if change.Contents == nil && (r.Method == http.MethodPost || (change.Types == nil && change.Name == nil)) {
		return change, errors.New("creating a source requires contents; updating requires contents, column_types or a new name")
	}
	if change.Contents != nil && len(*change.Contents) > models.MaxCSVBytes {
		return change, &http.MaxBytesError{Limit: models.MaxCSVBytes}
	}
	return change, nil
}
