package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"
	"errors"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Serialize state writers per project, including first inserts and context deletion.
func (s *Storage) WithDynamicState(ctx context.Context, project int, apply func(models.DynamicState) error) error {
	return s.withStateTransaction(ctx, project, func(tx *sqlx.Tx) error {
		return apply(projectStateTx{ctx: ctx, project: project, tx: tx})
	})
}

func (s *Storage) withStateTransaction(ctx context.Context, project int, apply func(*sqlx.Tx) error) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1735290732,$1)", project); err != nil {
		return err
	}
	if err = apply(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type projectStateTx struct {
	ctx     context.Context
	project int
	tx      *sqlx.Tx
}

func readState(ctx context.Context, q sqlx.QueryerContext, project int, contextName, key string) (*string, error) {
	var value string
	err := sqlx.GetContext(ctx, q, &value, "SELECT value FROM dynamic_state_values WHERE project_id=$1 AND context_name=$2 AND state_key=$3", project, contextName, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func (s *Storage) ReadDynamicState(ctx context.Context, project int, contextName, key string) (*string, error) {
	return readState(ctx, s.db, project, contextName, key)
}
func (s projectStateTx) Get(contextName, key string) (*string, error) {
	return readState(s.ctx, s.tx, s.project, contextName, key)
}
func (s projectStateTx) Set(contextName, key, value string) error {
	_, err := s.tx.ExecContext(s.ctx, `INSERT INTO dynamic_state_values(project_id,context_name,state_key,value) VALUES($1,$2,$3,$4)
        ON CONFLICT(project_id,context_name,state_key) DO UPDATE SET value=excluded.value`, s.project, contextName, key, value)
	return err
}
func (s projectStateTx) Delete(contextName, key string) error {
	_, err := s.tx.ExecContext(s.ctx, "DELETE FROM dynamic_state_values WHERE project_id=$1 AND context_name=$2 AND state_key=$3", s.project, contextName, key)
	return err
}
func (s projectStateTx) DeleteContext(contextName string) error {
	_, err := s.tx.ExecContext(s.ctx, "DELETE FROM dynamic_state_values WHERE project_id=$1 AND context_name=$2", s.project, contextName)
	return err
}

func (s *Storage) DefaultStateContext(ctx context.Context, project int) (string, error) {
	var source string
	err := s.db.GetContext(ctx, &source, "SELECT default_context_expression FROM project_state_settings WHERE project_id=$1", project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return source, err
}
func (s *Storage) PutDefaultStateContext(ctx context.Context, project int, source string) error {
	if source == "" {
		_, err := s.execAuditedChange(ctx, "DELETE FROM project_state_settings WHERE project_id=$1", project)
		return err
	}
	_, err := s.execAuditedChange(ctx, `INSERT INTO project_state_settings(project_id,default_context_expression) VALUES($1,$2)
        ON CONFLICT(project_id) DO UPDATE SET default_context_expression=excluded.default_context_expression`, project, source)
	return err
}

// Read all conditions for one candidate from the same PostgreSQL snapshot.
func (s *Storage) ReadStateValues(ctx context.Context, project int, addresses []models.StateAddress) (map[models.StateAddress]string, error) {
	names, keys := make([]string, len(addresses)), make([]string, len(addresses))
	for i, a := range addresses {
		names[i], keys[i] = a.Context, a.Key
	}
	rows, err := s.db.QueryContext(ctx, `SELECT context_name,state_key,value FROM dynamic_state_values WHERE project_id=$1 AND
        (context_name,state_key) IN (SELECT * FROM unnest($2::text[],$3::text[]))`, project, pq.Array(names), pq.Array(keys))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := make(map[models.StateAddress]string)
	for rows.Next() {
		var a models.StateAddress
		var value string
		if err := rows.Scan(&a.Context, &a.Key, &value); err != nil {
			return nil, err
		}
		values[a] = value
	}
	return values, rows.Err()
}

func listState(ctx context.Context, q sqlx.QueryerContext, project int, name string, limit int) ([]string, error) {
	// Check the aggregate size in the same snapshot before pulling values across the wire.
	rows, err := q.QueryxContext(ctx, `WITH items AS MATERIALIZED (
        SELECT state_key,value FROM dynamic_state_values WHERE project_id=$1 AND context_name=$2 LIMIT 4097
    ), budget AS (SELECT count(*)<=4096 AND coalesce(sum(octet_length(value)+1),0)<=$3 AS fits FROM items)
    SELECT CASE WHEN fits THEN value END FROM items,budget ORDER BY state_key COLLATE "C"`, project, name, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := []string{}
	for rows.Next() {
		var v sql.NullString
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		if !v.Valid {
			return nil, errors.New("state collection exceeds template limit")
		}
		values = append(values, v.String)
	}
	return values, rows.Err()
}
func (s *Storage) ListDynamicState(ctx context.Context, project int, name string, limit int) ([]string, error) {
	return listState(ctx, s.db, project, name, limit)
}
func (s projectStateTx) List(name string, limit int) ([]string, error) {
	return listState(s.ctx, s.tx, s.project, name, limit)
}

func (s *Storage) ResetProjectState(ctx context.Context, project int) error {
	return s.withStateTransaction(ctx, project, func(tx *sqlx.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM dynamic_state_values WHERE project_id=$1", project); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, resetRestScenarios, project)
		return err
	})
}
