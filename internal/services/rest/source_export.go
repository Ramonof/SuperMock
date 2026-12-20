package rest

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"errors"
	"net/http"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

// Request one row beyond the storage budget so an oversized table fails
// instead of silently producing a partial file.
func exportSelection(driver, _ string) dbsource.Selection {
	switch driver {
	case "oracle":
		return dbsource.Selection{Clause: " FETCH FIRST 10001 ROWS ONLY"}
	case "sqlserver":
		return dbsource.Selection{Clause: " ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 10001 ROWS ONLY"}
	default:
		return dbsource.Selection{Clause: " LIMIT 10001"}
	}
}

func (s *Rest) exportDatabaseCSV(w http.ResponseWriter, r *http.Request, entry models.SourceEntry) {
	store, ok := s.stubProvider.(databaseTableReader)
	if !ok {
		http.Error(w, "database source storage unavailable", 500)
		return
	}
	table, err := store.SelectDatabaseRows(r.Context(), entry.ProjectID, entry.ProjectID, entry.Name, exportSelection)
	if errors.Is(err, sql.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "could not export this source within the database selection limits", 502)
		return
	}
	var buf bytes.Buffer
	writer := csv.NewWriter(&buf)
	if len(table.Columns) > 0 {
		_ = writer.Write(table.Columns)
	}
	fields := make([]string, len(table.Columns))
	for _, row := range table.Rows {
		for j, raw := range row {
			fields[j] = table.Cell(j, raw).Text()
		}
		// An empty line would be skipped entirely by a CSV reader.
		if len(fields) == 1 && fields[0] == "" {
			writer.Flush()
			buf.WriteString("\"\"\n")
		} else {
			_ = writer.Write(fields)
		}
	}
	writer.Flush()
	if buf.Len() > models.MaxCSVBytes {
		http.Error(w, "CSV export exceeds 2 MiB", 422)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+entry.Name+`.csv"`)
	_, _ = w.Write(buf.Bytes())
}
