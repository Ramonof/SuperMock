package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func (s *Storage) GraphQLSchema(ctx context.Context, project int) (models.GraphQLRuntime, error) {
	var state models.GraphQLRuntime
	err := s.db.QueryRowContext(ctx, "SELECT document,federated,revision FROM project_graphql_schemas WHERE project_id=$1", project).Scan(&state.Document, &state.Federated, &state.Revision)
	return state, err
}

func (s *Storage) PutGraphQLSchema(ctx context.Context, project int, document string, federated bool) error {
	return s.PutGraphQLSchemaAtRevision(ctx, project, document, federated, nil)
}

func (s *Storage) PutGraphQLSchemaAtRevision(ctx context.Context, project int, document string, federated bool, revision *int64) error {
	const insert = `INSERT INTO project_graphql_schemas(project_id,document,federated) VALUES($1,$2,$3)`
	query := insert + ` ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, revision=EXCLUDED.revision,federated=EXCLUDED.federated`
	args := []any{project, document, federated}
	if revision != nil {
		if *revision == 0 {
			query = insert + " ON CONFLICT(project_id) DO NOTHING"
		} else {
			query = `UPDATE project_graphql_schemas SET document=$2,federated=$3,revision=DEFAULT WHERE project_id=$1 AND revision=$4`
			args = append(args, *revision)
		}
	}
	return s.writeSchemaRevision(ctx, query, args...)
}

func (s *Storage) writeSchemaRevision(ctx context.Context, query string, args ...any) error {
	result, err := s.execAuditedChange(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return storage.ErrConflict
	}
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
	return s.PutGraphQLGenerationAtRevision(ctx, project, settings, nil)
}

func (s *Storage) PutGraphQLGenerationAtRevision(ctx context.Context, project int, settings string, revision *int64) error {
	const query = "UPDATE project_graphql_schemas SET generation=$2::json, revision=DEFAULT WHERE project_id=$1"
	if revision != nil {
		return s.writeSchemaRevision(ctx, query+" AND revision=$3", project, settings, *revision)
	}
	return s.updateGraphQLSetting(ctx, query, project, settings)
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
	return s.DeleteGraphQLSchemaAtRevision(ctx, project, nil)
}

func (s *Storage) DeleteGraphQLSchemaAtRevision(ctx context.Context, project int, revision *int64) error {
	const query = "DELETE FROM project_graphql_schemas WHERE project_id=$1"
	if revision != nil {
		return s.writeSchemaRevision(ctx, query+" AND revision=$2", project, *revision)
	}
	_, err := s.execAuditedChange(ctx, query, project)
	return err
}
