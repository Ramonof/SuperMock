package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/mockjwt"
	"github.com/jmoiron/sqlx"
)

// Never open a second pooled connection while preparing a stateful response.
func (s projectStateTx) MockJWTKeys(ctx context.Context, project int) (*mockjwt.Keys, error) {
	if project != s.project {
		return nil, sql.ErrNoRows
	}
	return projectMockKeys(ctx, s.tx, project)
}

func (s *Storage) MockJWTKeys(ctx context.Context, project int) (*mockjwt.Keys, error) {
	var envelope []byte
	err := s.db.GetContext(ctx, &envelope, "SELECT key_envelope FROM project_mock_jwt WHERE project_id=$1", project)
	if err == nil {
		return mockjwt.Open(project, envelope)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	keys, err := projectMockKeys(ctx, tx, project)
	if err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}

func projectMockKeys(ctx context.Context, tx *sqlx.Tx, project int) (*mockjwt.Keys, error) {
	// Initial creation is serialized across processes. A missing project
	// must not trigger key generation or create an orphaned credential.
	var envelope []byte
	if err := tx.GetContext(ctx, &envelope, "SELECT key_envelope FROM project_mock_jwt WHERE project_id=$1", project); err == nil {
		return mockjwt.Open(project, envelope)
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1735290733,$1)", project); err != nil {
		return nil, err
	}
	err := tx.GetContext(ctx, &envelope, `SELECT j.key_envelope FROM projects p LEFT JOIN project_mock_jwt j ON p.id=j.project_id WHERE p.id=$1`, project)
	if err != nil {
		return nil, err
	}
	if envelope == nil {
		envelope, err = mockjwt.Generate(project)
		if err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO project_mock_jwt(project_id,key_envelope) VALUES($1,$2)", project, envelope); err != nil {
			return nil, err
		}
	}
	return mockjwt.Open(project, envelope)
}
