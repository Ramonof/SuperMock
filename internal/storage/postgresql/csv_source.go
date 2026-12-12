package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) ListCSVSources(ctx context.Context, project int) ([]models.CSVSourceInfo, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name,columns,row_count FROM project_csv_sources WHERE project_id=$1 ORDER BY name", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.CSVSourceInfo{}
	for rows.Next() {
		var source models.CSVSourceInfo
		if err := rows.Scan(&source.Name, pq.Array(&source.Columns), &source.RowCount); err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func (s *Storage) CSVContents(ctx context.Context, project int, name string) (string, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT contents FROM project_csv_sources WHERE project_id=$1 AND name=$2", project, name).Scan(&data)
	return data, err
}

func (s *Storage) SaveCSVSource(ctx context.Context, project int, info models.CSVSourceInfo, contents string, replace bool) (bool, error) {
	query := `INSERT INTO project_csv_sources(project_id,name,columns,row_count,contents) VALUES($1,$2,$3,$4,$5) ON CONFLICT(project_id,name) DO NOTHING`
	if replace {
		query = `UPDATE project_csv_sources SET columns=$3,row_count=$4,contents=$5 WHERE project_id=$1 AND name=$2`
	}
	result, err := s.execAuditedChange(ctx, query, project, info.Name, pq.Array(info.Columns), info.RowCount, contents)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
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
