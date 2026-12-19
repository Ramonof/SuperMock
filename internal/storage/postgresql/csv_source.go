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
	return s.listSourceInfo(ctx, project, `SELECT 0,name,columns,row_count,column_types FROM project_csv_sources WHERE project_id=$1 ORDER BY name`)
}

func (s *Storage) ListSharedCSVSources(ctx context.Context, project int) ([]models.CSVSourceInfo, error) {
	return s.listSourceInfo(ctx, project, `SELECT src.project_id,src.name,src.columns,src.row_count,src.column_types
        FROM project_csv_source_shares sh JOIN project_csv_sources src USING(project_id,name)
        WHERE sh.recipient_project_id=$1 ORDER BY src.name,src.project_id`)
}

func (s *Storage) listSourceInfo(ctx context.Context, project int, query string) ([]models.CSVSourceInfo, error) {
	rows, err := s.db.QueryContext(ctx, query, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.CSVSourceInfo{}
	for rows.Next() {
		var source models.CSVSourceInfo
		var types []byte
		if err := rows.Scan(&source.SourceProjectID, &source.Name, pq.Array(&source.Columns), &source.RowCount, &types); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(types, &source.ColumnTypes); err != nil {
			return nil, err
		}
		result = append(result, source)
	}
	return result, rows.Err()
}

func csvLookup(ctx context.Context) string {
	return "SELECT contents,column_types FROM project_csv_sources WHERE project_id=$1 AND name=$2" + sourceScopeClause(ctx, "csv")
}

func (s *Storage) CSVContents(ctx context.Context, project int, name string) (models.CSVSourceData, error) {
	return scanCSVData(s.db.QueryRowContext(ctx, csvLookup(ctx), project, name))
}

func (s *Storage) SharedCSVContents(ctx context.Context, recipient, owner int, name string) (models.CSVSourceData, error) {
	return scanCSVData(s.db.QueryRowContext(ctx, `SELECT src.contents,src.column_types FROM project_csv_source_shares sh
        JOIN project_csv_sources src USING(project_id,name)
        WHERE sh.recipient_project_id=$1 AND sh.project_id=$2 AND sh.name=$3`, recipient, owner, name))
}

func scanCSVData(row *sql.Row) (models.CSVSourceData, error) {
	var data models.CSVSourceData
	var types []byte
	err := row.Scan(&data.Contents, &types)
	if err == nil {
		err = json.Unmarshal(types, &data.ColumnTypes)
	}
	return data, err
}

func (s *Storage) SaveCSVSource(ctx context.Context, project int, name string, change models.CSVSourceChange, replace bool) (*models.CSVSourceInfo, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var data models.CSVSourceData
	newName := name
	if change.Name != nil {
		if !replace || !models.ValidCSVSourceName(*change.Name) {
			return nil, models.ErrInvalidCSVSource
		}
		newName = *change.Name
	}
	query := `INSERT INTO project_csv_sources(project_id,name,columns,row_count,contents,column_types) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id,name) DO NOTHING`
	if replace {
		var existing []byte
		err = tx.QueryRowContext(ctx, csvLookup(ctx)+" FOR UPDATE", project, name).Scan(&data.Contents, &existing)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(existing, &data.ColumnTypes); err != nil {
			return nil, err
		}
		query = `UPDATE project_csv_sources SET name=$2,columns=$3,row_count=$4,contents=$5,column_types=$6 WHERE project_id=$1 AND name=$7`
	}
	if change.Contents != nil {
		data.Contents = *change.Contents
	}
	if change.Types != nil {
		data.ColumnTypes = change.Types
	}
	if data.ColumnTypes == nil {
		data.ColumnTypes = models.CSVColumnTypes{}
	}
	table, err := data.Table()
	if err != nil {
		return nil, fmt.Errorf("%w: %v", models.ErrInvalidCSVSource, err)
	}
	info := models.CSVSourceInfo{Name: newName, Columns: table.Columns, RowCount: len(table.Rows), ColumnTypes: data.ColumnTypes}
	raw, err := json.Marshal(data.ColumnTypes)
	if err != nil {
		return nil, err
	}
	args := []any{project, newName, pq.Array(info.Columns), info.RowCount, data.Contents, string(raw)}
	if replace {
		args = append(args, name)
	}
	result, err := tx.ExecContext(ctx, query, args...)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return nil, models.ErrCSVNameConflict
	}
	if err != nil {
		return nil, err
	}
	count, err := result.RowsAffected()
	if err != nil || count == 0 {
		return nil, err
	}
	if name != newName {
		_, err = tx.ExecContext(ctx, `UPDATE reststubs AS stub SET request_conditions=jsonb_set(request_conditions,'{dataSource,name}',to_jsonb($3::text))
            WHERE request_conditions #>> '{dataSource,name}'=$2 AND COALESCE(request_conditions #>> '{dataSource,kind}','') IN ('','csv')
            AND ((project_id=$1 AND COALESCE(request_conditions #>> '{dataSource,sourceProjectId}','0') IN ('0', $1::int::text))
                OR (request_conditions #> '{dataSource,sourceProjectId}'=to_jsonb($1::int) AND EXISTS
                    (SELECT FROM project_csv_source_shares WHERE project_id=$1 AND name=$3 AND recipient_project_id=stub.project_id)))`, project, name, newName)
		if errors.As(err, &pg) && pg.Code == "23P01" {
			return nil, models.ErrCSVBindingConflict
		}
		if err != nil {
			return nil, err
		}
	}
	return &info, tx.Commit()
}

func (s *Storage) DeleteCSVSource(ctx context.Context, project int, name string) error {
	res, err := s.execAuditedChange(ctx, "DELETE FROM project_csv_sources WHERE project_id=$1 AND name=$2"+sourceScopeClause(ctx, "csv"), project, name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (s *Storage) CSVSourceRecipients(ctx context.Context, owner int, name string) ([]int64, error) {
	var ids pq.Int64Array
	err := s.db.QueryRowContext(ctx, `SELECT ARRAY(SELECT recipient_project_id FROM project_csv_source_shares sh
        WHERE sh.project_id=src.project_id AND sh.name=src.name ORDER BY recipient_project_id)
        FROM project_csv_sources src WHERE src.project_id=$1 AND src.name=$2`, owner, name).Scan(&ids)
	return ids, err
}

func (s *Storage) SetCSVSourceShare(ctx context.Context, owner int, name string, recipient int, grant bool) error {
	query := `DELETE FROM project_csv_source_shares WHERE project_id=$1 AND name=$2 AND recipient_project_id=$3`
	if grant {
		query = `INSERT INTO project_csv_source_shares(project_id,name,recipient_project_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`
	}
	_, err := s.execAuditedChange(ctx, query, owner, name, recipient)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}
