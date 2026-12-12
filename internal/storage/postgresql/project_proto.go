package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"fmt"
)

func (storage *Storage) GetProtoByNameInProject(ctx context.Context, projectID int, name string) (models.GrpcProto, error) {
	const op = "storage.postgres.GetProtoByNameInProject"
	var res models.GrpcProto
	err := storage.db.GetContext(ctx, &res, `SELECT id, service_name, project_id, created_at, proto_file
		FROM grpc_protos WHERE project_id=$1 AND service_name=$2`, projectID, name)
	if err != nil {
		return models.GrpcProto{}, fmt.Errorf("%s: %w", op, err)
	}
	return res, nil
}
