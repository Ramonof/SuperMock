package postgresql

import (
	"context"
	"database/sql"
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
	rows, err := s.db.QueryContext(ctx, "SELECT "+connectionColumns+" FROM external_database_connections ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []dbsource.Connection{}
	for rows.Next() {
		c, err := scanConnection(rows, nil)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Storage) SaveDatabaseConnection(ctx context.Context, id string, input dbsource.Input) (dbsource.Connection, error) {
	var c dbsource.Connection
	if err := input.Config.Validate(); err != nil {
		return c, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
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
	result, err := s.db.ExecContext(ctx, "DELETE FROM external_database_connections WHERE id=$1", id)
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
