package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
)

func (s *Storage) GraphQLSchema(ctx context.Context, project int) (string, bool, error) {
	var federated bool
	var document string
	err := s.db.QueryRowContext(ctx, "SELECT document,federated FROM project_graphql_schemas WHERE project_id=$1", project).Scan(&document, &federated)
	return document, federated, err
}

func (s *Storage) PutGraphQLSchema(ctx context.Context, project int, document string, federated bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO project_graphql_schemas(project_id,document,federated) VALUES($1,$2,$3)
		ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, revision=EXCLUDED.revision,federated=EXCLUDED.federated`, project, document, federated)
	return err
}

func (s *Storage) GraphQLRuntime(ctx context.Context, project int, known int64) (models.GraphQLRuntime, error) {
	var state models.GraphQLRuntime
	err := s.db.QueryRowContext(ctx, `SELECT revision,
		CASE WHEN revision=$2 OR $2=-1 THEN '' ELSE document END,
		CASE WHEN revision=$2 THEN '' ELSE generation::text END, validation_mode, record_calls, federated
		FROM project_graphql_schemas WHERE project_id=$1`, project, known).Scan(&state.Revision, &state.Document, &state.Generation, &state.Validation, &state.Recording, &state.Federated)
	return state, err
}

func (s *Storage) PutGraphQLRecording(ctx context.Context, project int, enabled bool) error {
	var revision int64
	return s.db.QueryRowContext(ctx, "UPDATE project_graphql_schemas SET record_calls=$2, revision=DEFAULT WHERE project_id=$1 RETURNING revision", project, enabled).Scan(&revision)
}

func (s *Storage) PutGraphQLValidation(ctx context.Context, project int, mode string) error {
	var revision int64
	return s.db.QueryRowContext(ctx, "UPDATE project_graphql_schemas SET validation_mode=$2,revision=DEFAULT WHERE project_id=$1 RETURNING revision", project, mode).Scan(&revision)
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
