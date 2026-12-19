package rest

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"SuperStub/internal/domain/models"
)

type sourceMetadataReader interface {
	SourceMetadata(context.Context, models.SourceEntry, bool) (models.SourceMetadata, models.CSVSourceData, error)
}

type sourceDetails struct {
	models.SourceMetadata
	Type string          `json:"type"`
	Rows json.RawMessage `json:"rows,omitempty"`
}

func (s *Rest) readSourceMetadata(w http.ResponseWriter, r *http.Request, entry models.SourceEntry, q url.Values) {
	view := q.Get("data-view")
	if len(q["data-view"]) > 1 || q.Has("data-view") && view != "none" && view != "preview" {
		http.Error(w, "data-view must be none or preview", 400)
		return
	}
	reader, ok := s.stubProvider.(sourceMetadataReader)
	if !ok {
		http.Error(w, "source metadata unavailable", 500)
		return
	}
	metadata, csv, err := reader.SourceMetadata(r.Context(), entry, view == "preview")
	if err != nil {
		sourceAccessResult(w, r, err)
		return
	}
	details := sourceDetails{SourceMetadata: metadata, Type: strings.ToUpper(entry.Kind)}
	if view == "preview" {
		var table models.CSVTable
		if entry.Kind == "database" {
			store, ok := s.stubProvider.(databaseTableReader)
			if !ok {
				http.Error(w, "database source storage unavailable", 500)
				return
			}
			table, err = store.SelectDatabaseRows(r.Context(), entry.ProjectID, entry.ProjectID, entry.Name, previewSelection)
		} else {
			table, err = csv.Table()
		}
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		if err != nil {
			http.Error(w, "could not preview this source", 502)
			return
		}
		if len(table.Rows) > 10 {
			table.Rows = table.Rows[:10]
		}
		rows, err := encodeDataRows(table, models.MaxCSVBytes)
		if err != nil {
			http.Error(w, "preview exceeds response size limit", 422)
			return
		}
		details.Rows = json.RawMessage(rows)
	}
	writeJSON(w, map[string]any{"dataSource": details})
}
