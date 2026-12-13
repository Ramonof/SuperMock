package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) ListDatabaseSources(ctx context.Context, project int) ([]dbsource.Table, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT s.name,s.connection_id,s.schema_name,s.relation_name,c.driver FROM project_database_sources s JOIN external_database_connections c ON c.id=s.connection_id WHERE s.project_id=$1 ORDER BY s.name", project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []dbsource.Table{}
	for rows.Next() {
		var t dbsource.Table
		if err := rows.Scan(&t.Name, &t.ConnectionID, &t.Schema, &t.Relation, &t.Driver); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (s *Storage) SaveDatabaseSource(ctx context.Context, project int, t dbsource.Table, originalName string) error {
	query := `INSERT INTO project_database_sources(project_id,name,connection_id,schema_name,relation_name) VALUES($1,$2,$3,$4,$5)`
	args := []any{project, t.Name, t.ConnectionID, t.Schema, t.Relation}
	if originalName != "" {
		args = append(args, originalName)
		query = `UPDATE project_database_sources SET name=$2,connection_id=$3,schema_name=$4,relation_name=$5 WHERE project_id=$1 AND name=$6`
	}
	if err := t.Validate(); err != nil {
		return err
	}
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var driver string
	if err := tx.QueryRowContext(ctx, "SELECT driver FROM external_database_connections WHERE id=$1 FOR SHARE", t.ConnectionID).Scan(&driver); err != nil {
		return err
	}
	if err := t.ValidateDriver(driver); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, query, args...)
	var pg *pq.Error
	if errors.As(err, &pg) {
		if pg.Code == "23505" {
			return dbsource.ErrSourceExists
		}
		if pg.Code == "23503" {
			return sql.ErrNoRows
		}
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	if originalName != "" && originalName != t.Name {
		_, err = tx.ExecContext(ctx, `UPDATE reststubs SET request_conditions=jsonb_set(request_conditions,'{dataSource,name}',to_jsonb($3::text))
            WHERE project_id=$1 AND request_conditions #>> '{dataSource,kind}'='database' AND request_conditions #>> '{dataSource,name}'=$2`, project, originalName, t.Name)
		if errors.As(err, &pg) && pg.Code == "23P01" {
			return dbsource.ErrBindingConflict
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Storage) DeleteDatabaseSource(ctx context.Context, project int, name string) error {
	res, err := s.execAuditedChange(ctx, "DELETE FROM project_database_sources WHERE project_id=$1 AND name=$2", project, name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (s *Storage) SelectDatabaseRows(ctx context.Context, project int, name string, build dbsource.BuildSelection) (models.CSVTable, error) {
	var result models.CSVTable
	var c dbsource.Connection
	var schema, relation string
	var envelope []byte
	err := s.db.QueryRowContext(ctx, `SELECT c.id,c.name,c.driver,c.host,c.port,c.database_name,c.username,c.ssl_mode,c.password_envelope,s.schema_name,s.relation_name
        FROM project_database_sources s JOIN external_database_connections c ON c.id=s.connection_id
        WHERE s.project_id=$1 AND s.name=$2`, project, name).Scan(&c.ID, &c.Name, &c.Driver, &c.Host, &c.Port, &c.Database, &c.Username, &c.SSLMode, &envelope, &schema, &relation)
	if err != nil {
		return result, err
	}
	if err := (dbsource.Table{Schema: schema, Relation: relation}).ValidateDriver(c.Driver); err != nil {
		return result, err
	}
	password, err := dbsource.OpenPassword(c.ID, envelope)
	if err != nil {
		return result, err
	}
	db, err := c.Open(password)
	if err != nil {
		return result, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return result, errors.New("external database unavailable")
	}
	defer tx.Rollback()
	// Reject oversized rows on the server before the driver allocates their wire representation.
	filter := build(c.Driver)
	table := dbsource.QuoteIdentifier(c.Driver, schema) + "." + dbsource.QuoteIdentifier(c.Driver, relation)
	var rows *sql.Rows
	if c.Driver == "mysql" {
		rows, err = queryMySQLRows(ctx, tx, table, filter)
	} else {
		query := "SELECT CASE WHEN octet_length(j) <= 2097152 THEN j END FROM (SELECT row_to_json(t.*)::text AS j FROM " + table + " AS t" + filter.Clause + ") AS selected"
		rows, err = tx.QueryContext(ctx, query, filter.Args...)
	}
	if err != nil {
		return result, errors.New("external database selection failed")
	}
	defer rows.Close()
	size := 0
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return result, errors.New("could not read external row")
		}
		size += len(raw)
		if raw == nil || size > models.MaxCSVBytes || len(result.Rows) >= 10000 {
			return result, errors.New("external selection exceeds 2 MiB or 10000 rows")
		}
		if err := result.AppendJSONRow(raw); err != nil {
			return result, err
		}
	}
	if rows.Err() != nil {
		return result, errors.New("external database read interrupted")
	}
	return result, tx.Commit()
}
