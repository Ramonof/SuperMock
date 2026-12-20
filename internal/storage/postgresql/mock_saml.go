package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/mockidp"
)

func (s *Storage) MockSAMLKeys(ctx context.Context, project int) (*mockidp.SAMLKeys, error) {
	var raw []byte
	const lookup = "SELECT envelope FROM project_mock_saml WHERE project_id=$1"
	err := s.db.GetContext(ctx, &raw, lookup, project)
	if err == nil {
		return mockidp.OpenSAMLKeys(project, raw)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// Only first use locks the project, including across API replicas.
	var id int
	if err = tx.GetContext(ctx, &id, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", project); err != nil {
		return nil, err
	}
	err = tx.GetContext(ctx, &raw, lookup, project)
	if err == nil {
		return mockidp.OpenSAMLKeys(project, raw)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	keys, err := mockidp.NewSAMLKeys()
	if err != nil {
		return nil, err
	}
	raw, err = keys.Seal(project)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO project_mock_saml(project_id,envelope) VALUES($1,$2)", project, raw); err != nil {
		return nil, err
	}
	return keys, tx.Commit()
}
