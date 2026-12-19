package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) MockAuth(ctx context.Context, project int) (models.MockAuth, error) {
	var auth models.MockAuth
	err := s.db.QueryRowContext(ctx, `SELECT kind,username,header_name,secret,issuer,audiences FROM project_mock_auth WHERE project_id=$1`, project).
		Scan(&auth.Kind, &auth.Username, &auth.Header, &auth.Secret, &auth.Issuer, pq.Array(&auth.Audiences))
	if errors.Is(err, sql.ErrNoRows) {
		return models.MockAuth{Kind: "none"}, nil
	}
	return auth, err
}

func (s *Storage) SetMockAuth(ctx context.Context, project int, auth models.MockAuth) error {
	if auth.Kind == "none" {
		_, err := s.execAuditedChange(ctx, "DELETE FROM project_mock_auth WHERE project_id=$1", project)
		return err
	}
	_, err := s.execAuditedChange(ctx, `INSERT INTO project_mock_auth(project_id,kind,username,header_name,secret,issuer,audiences) VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(project_id) DO UPDATE SET kind=excluded.kind, username=excluded.username, header_name=excluded.header_name, secret=excluded.secret,
         issuer=excluded.issuer,audiences=excluded.audiences`, project, auth.Kind, auth.Username, auth.Header, auth.Secret, auth.Issuer, pq.Array(auth.Audiences))
	return err
}
