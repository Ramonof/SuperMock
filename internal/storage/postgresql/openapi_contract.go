package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
)

func (s *Storage) OpenAPIContract(ctx context.Context, project int, known int64) (models.OpenAPIContract, error) {
	var contract models.OpenAPIContract
	err := s.db.QueryRowContext(ctx, `SELECT revision, CASE WHEN revision=$2 OR $2=-1 THEN '' ELSE document END, validate_responses, mode
		FROM project_openapi_contracts WHERE project_id=$1`, project, known).Scan(&contract.Revision, &contract.Document, &contract.ValidateResponses, &contract.Mode)
	return contract, err
}

func (s *Storage) PutOpenAPIContract(ctx context.Context, project int, contract models.OpenAPIContract) error {
	_, err := s.execAuditedChange(ctx, `INSERT INTO project_openapi_contracts(project_id,document,validate_responses,mode) VALUES ($1,$2,$3,$4)
		ON CONFLICT(project_id) DO UPDATE SET document=EXCLUDED.document, validate_responses=EXCLUDED.validate_responses,
		mode=EXCLUDED.mode, revision=EXCLUDED.revision`, project, contract.Document, contract.ValidateResponses, contract.Mode)
	return err
}

func (s *Storage) DeleteOpenAPIContract(ctx context.Context, project int) error {
	_, err := s.execAuditedChange(ctx, "DELETE FROM project_openapi_contracts WHERE project_id=$1", project)
	return err
}
