package postgresql

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	storageerrors "SuperStub/internal/storage"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"os"
	"strconv"
)

func (storage *Storage) SaveGrpcStub(ctx context.Context, stub models.GrpcStub) (models.GrpcStub, error) {
	return storage.writeGrpcStub(ctx, stub, false)
}

func (storage *Storage) GetGrpcStubByFullPath(ctx context.Context, projectID int, path string) (models.GrpcStub, error) {
	const op = "storage.postgres.GetGrpcStubByFullPath"

	var newStub models.GrpcStub
	err := storage.db.QueryRowxContext(ctx,
		"SELECT id, name, created_at, path, response_body, status_code, status_reason, request_matcher, response_template FROM grpc_stubs WHERE project_id = $1 AND path = $2 ORDER BY id LIMIT 1",
		projectID, path,
	).Scan(&newStub.ID, &newStub.Name, &newStub.CreatedAt, &newStub.Path, &newStub.ResponseBody, &newStub.StatusCode, &newStub.StatusReason, &newStub.RequestMatcher, &newStub.ResponseTemplate)
	if err != nil {
		return models.GrpcStub{}, err
	}
	return newStub, nil
}

func (storage *Storage) GrpcStub(ctx context.Context, projectId string, stubId string) (models.GrpcStub, error) {
	const op = "storage.postgres.Stub"

	var newStub models.GrpcStub
	err := storage.db.QueryRowxContext(ctx,
		"SELECT id, name, created_at, path, response_body, status_code, status_reason, request_matcher, response_template FROM grpc_stubs WHERE id = $1 AND project_id = $2",
		stubId, projectId,
	).Scan(&newStub.ID, &newStub.Name, &newStub.CreatedAt, &newStub.Path, &newStub.ResponseBody, &newStub.StatusCode, &newStub.StatusReason, &newStub.RequestMatcher, &newStub.ResponseTemplate)
	if err != nil {
		return models.GrpcStub{}, err
	}
	return newStub, nil
}

func (storage *Storage) GrpcStubs(ctx context.Context, projectId string) ([]models.GrpcStub, error) {
	const op = "storage.postgres.GrpcStubs"
	var stubs []models.GrpcStub

	err := storage.db.SelectContext(ctx, &stubs, "SELECT * FROM grpc_stubs WHERE project_id = $1", projectId)

	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}

	return stubs, nil
}

func (storage *Storage) UpdateGrpcStub(ctx context.Context, stub models.GrpcStub) (int64, error) {
	_, err := storage.writeGrpcStub(ctx, stub, true)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return 1, nil
}

func (storage *Storage) DeleteGrpcStub(ctx context.Context, projectId string, stubId string) (int64, error) {
	result, err := storage.execAuditedChange(ctx, "DELETE FROM grpc_stubs WHERE id=$1 AND project_id=$2", stubId, projectId)
	if err != nil {
		return 0, fmt.Errorf("storage.postgres.DeleteGrpcStub: %w", err)
	}
	return result.RowsAffected()
}

func (storage *Storage) GetProtoByName(ctx context.Context, name string) (models.GrpcProto, error) {
	var rows []models.GrpcProto
	err := storage.db.SelectContext(ctx, &rows, "SELECT id, service_name, project_id, created_at, proto_file FROM grpc_protos WHERE service_name = $1 ORDER BY id LIMIT 2", name)
	if err != nil {
		return models.GrpcProto{}, err
	}
	if len(rows) == 0 {
		return models.GrpcProto{}, sql.ErrNoRows
	}
	if len(rows) > 1 {
		return models.GrpcProto{}, errors.New("proto package is registered in multiple projects")
	}
	return rows[0], nil
}

func (storage *Storage) SaveProto(ctx context.Context, projectId string, fileName string) (int64, error) {
	const op = "storage.postgres.SaveProto"

	id, err := strconv.Atoi(projectId)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	data, err := os.ReadFile(fileName)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	file, err := grpcschema.ParseSource(string(data))
	if err != nil {
		return 0, err
	}
	tx, err := storage.beginAuditedChange(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	defer tx.Rollback()
	var protoID int64
	err = tx.QueryRowContext(ctx, "INSERT INTO grpc_protos (service_name, project_id, proto_file) VALUES ($1,$2,$3) RETURNING id", file.Package(), id, string(data)).Scan(&protoID)
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return 0, fmt.Errorf("%w: %s", storageerrors.ErrConflict, pqErr.Constraint)
		}
		return 0, fmt.Errorf("%s: %w", op, err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("%s: %w", op, err)
	}
	return protoID, nil
}
