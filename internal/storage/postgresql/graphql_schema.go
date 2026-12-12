package postgresql

import "context"

func (s *Storage) GraphQLSchema(ctx context.Context, project int) (string, error) {
	var document string
	err := s.db.QueryRowContext(ctx, "SELECT document FROM project_graphql_schemas WHERE project_id=$1", project).Scan(&document)
	return document, err
}

func (s *Storage) PutGraphQLSchema(ctx context.Context, project int, document string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_graphql_schemas(project_id,document) VALUES($1,$2)
		ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document`, project, document)
	return err
}

func (s *Storage) DeleteGraphQLSchema(ctx context.Context, project int) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM project_graphql_schemas WHERE project_id=$1", project)
	return err
}
