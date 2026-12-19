package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"SuperStub/internal/dbsource"
	"github.com/lib/pq"
)

const connectionColumns = "id,name,driver,host,port,database_name,username,ssl_mode"

func scanConnection(row interface{ Scan(...any) error }, envelope *[]byte) (dbsource.Connection, error) {
	var c dbsource.Connection
	fields := []any{&c.ID, &c.Name, &c.Driver, &c.Host, &c.Port, &c.Database, &c.Username, &c.SSLMode}
	if envelope != nil {
		fields = append(fields, envelope)
	}
	err := row.Scan(fields...)
	return c, err
}

func (s *Storage) DatabaseConnections(ctx context.Context) ([]dbsource.Connection, error) {
	entries, _, err := s.DatabaseConnectionPage(ctx, "", 0, 0)
	return entries, err
}

func (s *Storage) DatabaseConnection(ctx context.Context, id string) (dbsource.Connection, error) {
	return scanConnection(s.db.QueryRowContext(ctx, "SELECT "+connectionColumns+" FROM external_database_connections WHERE id=$1", id), nil)
}

func (s *Storage) DatabaseConnectionPage(ctx context.Context, filter string, limit, offset int) ([]dbsource.Connection, int, error) {
	// Project only public connection settings. The wrapped password must never
	// be included in the aggregate, even when returning the unpaged catalog.
	var payload []byte
	var total int
	err := s.db.QueryRowContext(ctx, `WITH matches AS (
        SELECT id,name,driver,host,port,database_name AS database,username,ssl_mode AS "sslMode"
        FROM external_database_connections WHERE strpos(lower(name),lower($1))>0
    )
    SELECT (SELECT count(*) FROM matches), COALESCE(json_agg(p ORDER BY name,id),'[]')
    FROM (SELECT * FROM matches ORDER BY name,id LIMIT NULLIF($2::int,0) OFFSET $3) p`, filter, limit, offset).Scan(&total, &payload)
	if err != nil {
		return nil, 0, err
	}
	var entries []dbsource.Connection
	err = json.Unmarshal(payload, &entries)
	return entries, total, err
}

func (s *Storage) SaveDatabaseConnection(ctx context.Context, id string, input dbsource.Input) (dbsource.Connection, error) {
	if err := input.Config.Validate(); err != nil {
		return dbsource.Connection{}, err
	}
	return s.writeDatabaseConnection(ctx, id, input, nil)
}

func (s *Storage) PatchDatabaseConnection(ctx context.Context, id string, patch dbsource.Patch) (dbsource.Connection, error) {
	if !dbsource.ValidID(id) {
		return dbsource.Connection{}, sql.ErrNoRows
	}
	return s.writeDatabaseConnection(ctx, id, dbsource.Input{}, &patch)
}

func (s *Storage) writeDatabaseConnection(ctx context.Context, id string, input dbsource.Input, patch *dbsource.Patch) (dbsource.Connection, error) {
	var c dbsource.Connection
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return c, err
	}
	defer tx.Rollback()
	var envelope []byte
	create := id == ""
	if create {
		if input.Password == "" {
			return c, dbsource.ErrPasswordRequired
		}
		if err = tx.QueryRowContext(ctx, "SELECT gen_random_uuid()::text").Scan(&id); err != nil {
			return c, err
		}
	} else {
		old, err := scanConnection(tx.QueryRowContext(ctx, "SELECT "+connectionColumns+",password_envelope FROM external_database_connections WHERE id=$1 FOR UPDATE", id), &envelope)
		if err != nil {
			return c, err
		}
		if patch != nil {
			input, err = patch.Apply(old.Config)
			if err != nil {
				return c, err
			}
		}
		if input.Password == "" && !input.Config.SameDestination(old.Config) {
			return c, dbsource.ErrPasswordRequired
		}
	}
	if input.Password != "" {
		envelope, err = dbsource.SealPassword(id, input.Password)
		if err != nil {
			return c, err
		}
	}
	query := `UPDATE external_database_connections SET name=$2,driver=$3,host=$4,port=$5,database_name=$6,username=$7,ssl_mode=$8,password_envelope=$9 WHERE id=$1`
	if create {
		query = "INSERT INTO external_database_connections(" + connectionColumns + ",password_envelope) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)"
	}
	_, err = tx.ExecContext(ctx, query, id, input.Name, input.Driver, input.Host, input.Port, input.Database, input.Username, input.SSLMode, envelope)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return c, dbsource.ErrConnectionName
	}
	if err != nil {
		return c, err
	}
	return dbsource.Connection{ID: id, Config: input.Config}, tx.Commit()
}

func (s *Storage) DeleteDatabaseConnection(ctx context.Context, id string) error {
	result, err := s.execAuditedChange(ctx, "DELETE FROM external_database_connections WHERE id=$1", id)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return dbsource.ErrConnectionUsed
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return sql.ErrNoRows
	}
	return err
}
