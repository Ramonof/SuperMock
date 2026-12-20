package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) CreateWireProject(ctx context.Context, name string, owner int, stubs []models.RestStub) (int, []models.RestStub, error) {
	return s.CreateWireProjectWithDocuments(ctx, name, owner, stubs, models.WireDocuments{})
}

func (s *Storage) CreateWireProjectWithDocuments(ctx context.Context, name string, owner int, stubs []models.RestStub, docs models.WireDocuments) (int, []models.RestStub, error) {
	return s.CreateWireProjectAtHost(ctx, name, "", owner, stubs, docs)
}

func (s *Storage) CreateWireProjectAtHost(ctx context.Context, name, hostname string, owner int, stubs []models.RestStub, docs models.WireDocuments) (int, []models.RestStub, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	id, err := insertOwnedProject(ctx, tx, name, owner)
	if err != nil {
		return 0, nil, err
	}
	if err = reserveMockHost(ctx, tx, id, hostname); err != nil {
		return 0, nil, err
	}
	if err = applyWireGRPC(ctx, tx, id, docs.GRPC, true); err != nil {
		return 0, nil, err
	}
	if err = applyWireDocuments(ctx, tx, id, docs); err != nil {
		return 0, nil, err
	}
	for _, stub := range stubs {
		stub.ProjectId = id
		if _, err := tx.NamedExecContext(ctx, wireInsertStatement(stub), &stub); err != nil {
			return 0, nil, wireWriteError(err)
		}
	}
	// Capture PostgreSQL defaults and IDs before any other writer can
	// change them. This snapshot is the version the first push must pin.
	var saved []models.RestStub
	if err = tx.SelectContext(ctx, &saved, "SELECT * FROM reststubs WHERE project_id=$1 ORDER BY id", id); err != nil {
		return 0, nil, err
	}
	if err := tx.Commit(); err != nil {
		return 0, nil, wireWriteError(err)
	}
	return id, saved, nil
}
