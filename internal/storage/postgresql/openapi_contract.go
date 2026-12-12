package postgresql

import "context"

func (s *Storage) OpenAPIContract(ctx context.Context, project int, known int64) (int64, string, error) {
	var revision int64
	var document string
	err := s.db.QueryRowContext(ctx, `SELECT revision, CASE WHEN revision=$2 THEN '' ELSE document END
		FROM project_openapi_contracts WHERE project_id=$1`, project, known).Scan(&revision, &document)
	return revision, document, err
}

func (s *Storage) PutOpenAPIContract(ctx context.Context, project int, document string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_openapi_contracts(project_id,document) VALUES ($1,$2)
		ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, revision=EXCLUDED.revision`, project, document)
	return err
}

func (s *Storage) DeleteOpenAPIContract(ctx context.Context, project int) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM project_openapi_contracts WHERE project_id=$1", project)
	return err
}
