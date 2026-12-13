package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/dbsource"
	"github.com/lib/pq"
)

func (s *Storage) ListSharedDatabaseSources(ctx context.Context, recipient int) ([]dbsource.SharedTable, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.project_id,s.name,c.driver FROM project_database_source_shares sh
    JOIN project_database_sources s USING(project_id,name)
    JOIN external_database_connections c ON c.id=s.connection_id
    WHERE sh.recipient_project_id=$1 ORDER BY s.name,s.project_id`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []dbsource.SharedTable{}
	for rows.Next() {
		var t dbsource.SharedTable
		if err := rows.Scan(&t.SourceProjectID, &t.Name, &t.Driver); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (s *Storage) DatabaseSourceRecipients(ctx context.Context, owner int, name string) ([]int64, error) {
	var ids pq.Int64Array
	err := s.db.QueryRowContext(ctx, `SELECT ARRAY(SELECT recipient_project_id FROM project_database_source_shares sh
        WHERE sh.project_id=src.project_id AND sh.name=src.name ORDER BY recipient_project_id)
        FROM project_database_sources src WHERE src.project_id=$1 AND src.name=$2`, owner, name).Scan(&ids)
	return ids, err
}

func (s *Storage) SetDatabaseSourceShare(ctx context.Context, owner int, name string, recipient int, grant bool) error {
	query := `DELETE FROM project_database_source_shares WHERE project_id=$1 AND name=$2 AND recipient_project_id=$3`
	if grant {
		query = `INSERT INTO project_database_source_shares(project_id,name,recipient_project_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`
	}
	_, err := s.execAuditedChange(ctx, query, owner, name, recipient)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}
