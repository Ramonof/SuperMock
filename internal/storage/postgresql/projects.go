package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"fmt"
)

func (storage *Storage) SaveProject(ctx context.Context, stub models.Project) (models.Project, error) {
	const op = "storage.postgres.SaveProject"

	err := storage.scanAuditedChange(ctx, "INSERT INTO projects (name) VALUES ($1) RETURNING id, created_at", []any{stub.Name}, &stub.ID, &stub.CreatedAt)
	if err != nil {
		return models.Project{}, fmt.Errorf("%s: %w", op, err)
	}

	return stub, nil
}

func (storage *Storage) GetByIdProject(ctx context.Context, stubId int) (models.Project, error) {
	const op = "storage.postgres.Stub"

	var newStub models.Project
	err := storage.db.QueryRowxContext(ctx,
		"SELECT id, name, created_at FROM projects WHERE id = $1",
		stubId,
	).Scan(&newStub.ID, &newStub.Name, &newStub.CreatedAt)
	if err != nil {
		return models.Project{}, err
	}
	return newStub, nil
}

func (storage *Storage) GetAllProjects(ctx context.Context) ([]models.Project, error) {
	const op = "storage.postgres.GrpcStubs"
	var stubs []models.Project

	err := storage.db.SelectContext(ctx, &stubs, "SELECT * FROM projects")

	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return stubs, nil
}
