package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

// Only fetch CSV contents for an explicit preview and from the same snapshot
// as the column definitions. Database details never require a live connection.
func (s *Storage) SourceMetadata(ctx context.Context, e models.SourceEntry, preview bool) (models.SourceMetadata, models.CSVSourceData, error) {
	m := models.SourceMetadata{SourceEntry: e}
	var data models.CSVSourceData
	id, ok := models.SourceScope(ctx)
	if !ok || id != e.ID {
		return m, data, sql.ErrNoRows
	}
	if e.Kind == "database" {
		err := s.db.QueryRowContext(ctx, `SELECT d.revision,d.changed_at,c.driver
            FROM source_directory d JOIN project_database_sources b ON (b.project_id,b.name)=(d.project_id,d.database_name)
            JOIN external_database_connections c ON c.id=b.connection_id
            WHERE d.id=$1 AND d.project_id=$2 AND d.database_name=$3`, id, e.ProjectID, e.Name).Scan(&m.Version, &m.LastUpdatedTime, &m.Driver)
		return m, data, err
	}
	var columns []string
	var types []byte
	err := s.db.QueryRowContext(ctx, `SELECT d.revision,d.changed_at,s.columns,s.column_types,s.row_count,
        CASE WHEN $4 THEN s.contents ELSE '' END
        FROM source_directory d JOIN project_csv_sources s ON (s.project_id,s.name)=(d.project_id,d.csv_name)
        WHERE d.id=$1 AND d.project_id=$2 AND d.csv_name=$3`, id, e.ProjectID, e.Name, preview).
		Scan(&m.Version, &m.LastUpdatedTime, pq.Array(&columns), &types, &m.RowCount, &data.Contents)
	if err != nil {
		return m, data, err
	}
	if err = json.Unmarshal(types, &data.ColumnTypes); err != nil {
		return m, data, err
	}
	for _, name := range columns {
		spec := data.ColumnTypes[name]
		if spec.Type == "" {
			spec.Type = "STRING"
		}
		m.Columns = append(m.Columns, models.SourceColumn{Name: name, Type: models.SourceColumnType{Name: spec.Type, Format: spec.Format, Locale: spec.Locale}})
	}
	return m, data, nil
}
