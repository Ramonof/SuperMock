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
	_, err := s.execAuditedChange(ctx, `INSERT INTO project_graphql_schemas(project_id,document,federated) VALUES($1,$2,$3)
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
	return s.updateGraphQLSetting(ctx, "UPDATE project_graphql_schemas SET record_calls=$2, revision=DEFAULT WHERE project_id=$1", project, enabled)
}

func (s *Storage) PutGraphQLValidation(ctx context.Context, project int, mode string) error {
	return s.updateGraphQLSetting(ctx, "UPDATE project_graphql_schemas SET validation_mode=$2,revision=DEFAULT WHERE project_id=$1", project, mode)
}

func (s *Storage) PutGraphQLGeneration(ctx context.Context, project int, settings string) error {
	return s.updateGraphQLSetting(ctx, "UPDATE project_graphql_schemas SET generation=$2::json, revision=DEFAULT WHERE project_id=$1", project, settings)
}

func (s *Storage) updateGraphQLSetting(ctx context.Context, query string, project int, value any) error {
	res, err := s.execAuditedChange(ctx, query, project, value)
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
	_, err := s.execAuditedChange(ctx, "DELETE FROM project_graphql_schemas WHERE project_id=$1", project)
	return err
}
