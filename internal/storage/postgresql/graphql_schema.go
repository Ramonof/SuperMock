package postgresql

import (
	"context"
	"database/sql"
)

func (s *Storage) GraphQLSchema(ctx context.Context, project int) (string, error) {
	var document string
	err := s.db.QueryRowContext(ctx, "SELECT document FROM project_graphql_schemas WHERE project_id=$1", project).Scan(&document)
	return document, err
}

func (s *Storage) PutGraphQLSchema(ctx context.Context, project int, document string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_graphql_schemas(project_id,document) VALUES($1,$2)
		ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, revision=EXCLUDED.revision`, project, document)
	return err
}

func (s *Storage) GraphQLRuntime(ctx context.Context, project int, known int64) (revision int64, document string, settings string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT revision,
		CASE WHEN revision=$2 OR $2=-1 THEN '' ELSE document END,
		CASE WHEN revision=$2 THEN '' ELSE generation::text END
		FROM project_graphql_schemas WHERE project_id=$1`, project, known).Scan(&revision, &document, &settings)
	return
}

func (s *Storage) PutGraphQLGeneration(ctx context.Context, project int, settings string) error {
	res, err := s.db.ExecContext(ctx, "UPDATE project_graphql_schemas SET generation=$2::json, revision=DEFAULT WHERE project_id=$1", project, settings)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Storage) DeleteGraphQLSchema(ctx context.Context, project int) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM project_graphql_schemas WHERE project_id=$1", project)
	return err
}
