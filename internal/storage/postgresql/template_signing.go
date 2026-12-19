package postgresql

import (
	"SuperStub/internal/mocksign"
	"context"
	"database/sql"
	"errors"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func readTemplateSigner(ctx context.Context, q sqlx.QueryerContext, project int) (*mocksign.Signer, error) {
	var envelope []byte
	if err := sqlx.GetContext(ctx, q, &envelope, "SELECT envelope FROM project_template_signing WHERE project_id=$1", project); err != nil {
		return nil, err
	}
	return mocksign.Open(project, envelope)
}

func (s *Storage) TemplateSigner(ctx context.Context, project int) (*mocksign.Signer, error) {
	return readTemplateSigner(ctx, s.db, project)
}

func (s projectStateTx) TemplateSigner(ctx context.Context, project int) (*mocksign.Signer, error) {
	if project != s.project {
		return nil, sql.ErrNoRows
	}
	return readTemplateSigner(ctx, s.tx, project)
}

func (s *Storage) SaveTemplateSigner(ctx context.Context, project int, input mocksign.Input) error {
	envelope, err := mocksign.Seal(project, input)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO project_template_signing(project_id,envelope) VALUES($1,$2)
        ON CONFLICT(project_id) DO UPDATE SET envelope=excluded.envelope`, project, envelope)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}

func (s *Storage) DeleteTemplateSigner(ctx context.Context, project int) error {
	return s.db.QueryRowContext(ctx, "DELETE FROM project_template_signing WHERE project_id=$1 RETURNING project_id", project).Scan(&project)
}
