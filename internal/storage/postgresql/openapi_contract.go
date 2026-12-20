package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

func (s *Storage) OpenAPIContract(ctx context.Context, project int, known int64) (models.OpenAPIContract, error) {
	var contract models.OpenAPIContract
	err := s.db.QueryRowContext(ctx, `SELECT revision, CASE WHEN revision=$2 OR $2=-1 THEN '' ELSE document END, validate_responses, mode, generate_stubs, generate_document, generate_defaults, public_documentation, portal_oidc
		FROM project_openapi_contracts WHERE project_id=$1`, project, known).Scan(&contract.Revision, &contract.Document, &contract.ValidateResponses, &contract.Mode, &contract.GenerateStubs, &contract.GenerateDocument, &contract.GenerateDefaults, &contract.PublicDocumentation, &contract.PortalOIDC)
	return contract, err
}

func (s *Storage) PutOpenAPIContract(ctx context.Context, project int, contract models.OpenAPIContract, revision *int64, generation models.OpenAPIStubGeneration) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := putOpenAPIContractTx(ctx, tx, project, contract, revision, generation); err != nil {
		return err
	}
	return openAPIStubWriteError(tx.Commit())
}

func putOpenAPIContractTx(ctx context.Context, tx *sqlx.Tx, project int, contract models.OpenAPIContract, revision *int64, generation models.OpenAPIStubGeneration) error {
	const insert = `INSERT INTO project_openapi_contracts(project_id,document,validate_responses,mode,generate_stubs,generate_document,generate_defaults,public_documentation,portal_oidc)
		VALUES ($1,$2,$3,$4,COALESCE($5,false),COALESCE($6,false),COALESCE($7,false),COALESCE($8,false),COALESCE($9,false))`
	args := []any{project, contract.Document, contract.ValidateResponses, contract.Mode, generation.Enabled, generation.GenerateDocument, generation.GenerateDefaults, generation.PublicDocumentation, generation.PortalOIDC}
	var query string
	switch {
	case revision == nil:
		query = insert + ` ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, validate_responses=EXCLUDED.validate_responses,
			mode=EXCLUDED.mode, revision=EXCLUDED.revision, generate_stubs=COALESCE($5,project_openapi_contracts.generate_stubs),
			generate_document=COALESCE($6,project_openapi_contracts.generate_document),
			generate_defaults=COALESCE($7,project_openapi_contracts.generate_defaults),
			public_documentation=COALESCE($8,project_openapi_contracts.public_documentation),portal_oidc=COALESCE($9,project_openapi_contracts.portal_oidc)`
	case *revision == 0:
		query = insert + " ON CONFLICT(project_id) DO NOTHING"
	default:
		query = `UPDATE project_openapi_contracts SET document=$2,validate_responses=$3,mode=$4,revision=DEFAULT,generate_stubs=COALESCE($5,generate_stubs),
			generate_document=COALESCE($6,generate_document),generate_defaults=COALESCE($7,generate_defaults),public_documentation=COALESCE($8,public_documentation),portal_oidc=COALESCE($9,portal_oidc)
			WHERE project_id=$1 AND revision=$10`
		args = append(args, *revision)
	}
	if generation.PreviousGroups != nil && (generation.Enabled == nil || *generation.Enabled) {
		if err := backfillOpenAPIExampleGroups(ctx, tx, project, generation.PreviousGroups); err != nil {
			return err
		}
	}
	var enabled, defaults bool
	err := tx.QueryRowContext(ctx, query+" RETURNING generate_stubs,generate_defaults", args...).Scan(&enabled, &defaults)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	if enabled {
		if generation.Build == nil {
			return errors.New("OpenAPI stub generator unavailable")
		}
		stubs, err := generation.Build(defaults)
		if err != nil {
			return err
		}
		if err := syncOpenAPIStubs(ctx, tx, project, contract.Document, stubs); err != nil {
			return openAPIStubWriteError(err)
		}
	}
	return nil
}

func (s *Storage) DeleteOpenAPIContract(ctx context.Context, project int, revision *int64) error {
	query := "DELETE FROM project_openapi_contracts WHERE project_id=$1"
	args := []any{project}
	if revision != nil {
		query += " AND revision=$2"
		args = append(args, *revision)
	}
	result, err := s.execAuditedChange(ctx, query, args...)
	return contractWriteResult(result, err, revision)
}

func contractWriteResult(result sql.Result, err error, revision *int64) error {
	if err != nil || revision == nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err == nil && changed == 0 {
		return storage.ErrConflict
	}
	return err
}

func lockPrototypeContract(ctx context.Context, tx *sqlx.Tx, project int) (models.OpenAPIContract, error) {
	var c models.OpenAPIContract
	err := tx.QueryRowContext(ctx, `SELECT document,validate_responses,generate_document
        FROM project_openapi_contracts WHERE project_id=$1 AND generate_document FOR UPDATE`, project).
		Scan(&c.Document, &c.ValidateResponses, &c.GenerateDocument)
	if errors.Is(err, sql.ErrNoRows) {
		return models.OpenAPIContract{}, nil
	}
	return c, err
}
