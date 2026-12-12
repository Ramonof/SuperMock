package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) ListCSVSources(ctx context.Context, project int) ([]models.CSVSourceInfo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name,columns,row_count,column_types FROM project_csv_sources WHERE project_id=$1 ORDER BY name", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.CSVSourceInfo{}
	for rows.Next() {
		var source models.CSVSourceInfo
		var types []byte
		if err := rows.Scan(&source.Name, pq.Array(&source.Columns), &source.RowCount, &types); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(types, &source.ColumnTypes); err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func (s *Storage) CSVContents(ctx context.Context, project int, name string) (models.CSVSourceData, error) {
	var data models.CSVSourceData
	var types []byte
	err := s.db.QueryRowContext(ctx, "SELECT contents,column_types FROM project_csv_sources WHERE project_id=$1 AND name=$2", project, name).Scan(&data.Contents, &types)
	if err == nil {
		err = json.Unmarshal(types, &data.ColumnTypes)
	}
	return data, err
}

func (s *Storage) SaveCSVSource(ctx context.Context, project int, name string, contents *string, types models.CSVColumnTypes, replace bool) (*models.CSVSourceInfo, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var data models.CSVSourceData
	query := `INSERT INTO project_csv_sources(project_id,name,columns,row_count,contents,column_types) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id,name) DO NOTHING`
	if replace {
		var existing []byte
		err = tx.QueryRowContext(ctx, `SELECT contents,column_types FROM project_csv_sources WHERE project_id=$1 AND name=$2 FOR UPDATE`, project, name).Scan(&data.Contents, &existing)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(existing, &data.ColumnTypes); err != nil {
			return nil, err
		}
		query = `UPDATE project_csv_sources SET columns=$3,row_count=$4,contents=$5,column_types=$6 WHERE project_id=$1 AND name=$2`
	}
	if contents != nil {
		data.Contents = *contents
	}
	if types != nil {
		data.ColumnTypes = types
	}
	if data.ColumnTypes == nil {
		data.ColumnTypes = models.CSVColumnTypes{}
	}
	table, err := data.Table()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", models.ErrInvalidCSVSource, err)
	}
	info := models.CSVSourceInfo{Name: name, Columns: table.Columns, RowCount: len(table.Rows), ColumnTypes: data.ColumnTypes}
	raw, err := json.Marshal(data.ColumnTypes)
	if err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, query, project, name, pq.Array(info.Columns), info.RowCount, data.Contents, string(raw))
	if err != nil {
		return nil, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return nil, err
	}
	return &info, tx.Commit()
}

func (s *Storage) DeleteCSVSource(ctx context.Context, project int, name string) error {
	res, err := s.execAuditedChange(ctx, "DELETE FROM project_csv_sources WHERE project_id=$1 AND name=$2", project, name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
