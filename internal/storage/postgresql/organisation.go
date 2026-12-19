package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) Organisation(ctx context.Context, id string) (models.Organisation, error) {
	var org models.Organisation
	err := s.db.QueryRowContext(ctx, `SELECT instance_id::text,organisation_name FROM audit_export_identity
   WHERE $1='self' OR instance_id::text=$1`, id).Scan(&org.ID, &org.Name)
	return org, err
}

func (s *Storage) RenameOrganisation(ctx context.Context, id, name string) (models.Organisation, error) {
	var org models.Organisation
	err := s.scanAuditedChange(ctx, `UPDATE audit_export_identity SET organisation_name=$2
   WHERE instance_id::text=$1 RETURNING instance_id::text,organisation_name`, []any{id, name}, &org.ID, &org.Name)
	return org, err
}
