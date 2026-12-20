package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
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
		if err := renameDatabaseBindings(ctx, tx, project, originalName, t.Name); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Delegated editors may rename a source, never redirect it to a different connection or relation.
func (s *Storage) RenameDatabaseSource(ctx context.Context, project int, originalName, newName string) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := "UPDATE project_database_sources SET name=$3 WHERE project_id=$1 AND name=$2" + sourceScopeClause(ctx, "database") + " RETURNING name"
	err = tx.QueryRowContext(ctx, query, project, originalName, newName).Scan(&newName)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return dbsource.ErrSourceExists
	}
	if err != nil {
		return err
	}
	if originalName != newName {
		if err := renameDatabaseBindings(ctx, tx, project, originalName, newName); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func renameDatabaseBindings(ctx context.Context, tx *sqlx.Tx, project int, originalName, newName string) error {
	_, err := tx.ExecContext(ctx, `UPDATE reststubs AS stub SET request_conditions=jsonb_set(request_conditions,'{dataSource,name}',to_jsonb($3::text))
            WHERE request_conditions #>> '{dataSource,kind}'='database' AND request_conditions #>> '{dataSource,name}'=$2
            AND ((stub.project_id=$1 AND COALESCE(request_conditions #>> '{dataSource,sourceProjectId}','0') IN ('0',$1::int::text))
                OR (request_conditions #> '{dataSource,sourceProjectId}'=to_jsonb($1::int) AND EXISTS
                    (SELECT FROM project_database_source_shares WHERE project_id=$1 AND name=$3 AND recipient_project_id=stub.project_id)))`, project, originalName, newName)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23P01" {
		return dbsource.ErrBindingConflict
	}
	if err != nil {
		return err
	}
	return nil
}

func (s *Storage) DeleteDatabaseSource(ctx context.Context, project int, name string) error {
	res, err := s.execAuditedChange(ctx, "DELETE FROM project_database_sources WHERE project_id=$1 AND name=$2"+sourceScopeClause(ctx, "database"), project, name)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (s *Storage) SelectDatabaseRows(ctx context.Context, recipient, owner int, name string, build dbsource.BuildSelection) (models.CSVTable, error) {
	var result models.CSVTable
	var c dbsource.Connection
	var schema, relation string
	var envelope []byte
	query := `SELECT c.id,c.name,c.driver,c.host,c.port,c.database_name,c.username,c.ssl_mode,c.password_envelope,s.schema_name,s.relation_name
        FROM project_database_sources s JOIN external_database_connections c ON c.id=s.connection_id
        WHERE s.project_id=$1 AND s.name=$2`
	query += sourceScopeClause(ctx, "database")
	args := []any{owner, name}
	if recipient != owner {
		query += ` AND EXISTS (SELECT FROM project_database_source_shares sh WHERE sh.project_id=s.project_id AND sh.name=s.name AND sh.recipient_project_id=$3)`
		args = append(args, recipient)
	}
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&c.ID, &c.Name, &c.Driver, &c.Host, &c.Port, &c.Database, &c.Username, &c.SSLMode, &envelope, &schema, &relation)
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
	table := dbsource.QuoteIdentifier(c.Driver, schema) + "." + dbsource.QuoteIdentifier(c.Driver, relation)
	filter := build(c.Driver, table)
	if filter.Empty {
		return result, nil
	}
	// The SQL Server driver rejects read-only transactions. Use a login
	// granted only SELECT on the configured views and roll back after reading.
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: c.Driver != "sqlserver" && c.Driver != "oracle"})
	if err != nil {
		return result, errors.New("external database unavailable")
	}
	defer tx.Rollback()
	// Reject oversized rows on the server before the driver allocates their wire representation.
	var rows *sql.Rows
	if c.Driver == "oracle" {
		if _, err = tx.ExecContext(ctx, "SET TRANSACTION READ ONLY"); err != nil {
			return result, errors.New("cannot open read-only database transaction")
		}
		query := `SELECT CASE WHEN DBMS_LOB.GETLENGTH(j)<=2097152 THEN j END FROM (SELECT JSON_OBJECT(t.* RETURNING BLOB) AS j FROM ` + table + " t" + filter.Clause + ") selected"
		rows, err = tx.QueryContext(ctx, query, filter.Args...)
	} else if c.Driver == "sqlserver" {
		query := `SELECT CASE WHEN DATALENGTH(sm.payload)<=4194304 THEN sm.payload END FROM ` + table +
			` AS t CROSS APPLY (SELECT (SELECT t.* FOR JSON PATH, INCLUDE_NULL_VALUES, WITHOUT_ARRAY_WRAPPER)) AS sm(payload)` + filter.Clause
		rows, err = tx.QueryContext(ctx, query, filter.Args...)
	} else if c.Driver == "mysql" {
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
	if c.Driver == "sqlserver" {
		return result, tx.Rollback()
	}
	return result, tx.Commit()
}
