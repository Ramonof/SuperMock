package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) CreateWireProject(ctx context.Context, name string, owner int, stubs []models.RestStub) (int, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := insertOwnedProject(ctx, tx, name, owner)
	if err != nil {
		return 0, err
	}
	for _, stub := range stubs {
		stub.ProjectId = id
		if _, err := tx.NamedExecContext(ctx, insertRestStub, &stub); err != nil {
			return 0, wireWriteError(err)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, wireWriteError(err)
	}
	return id, nil
}
