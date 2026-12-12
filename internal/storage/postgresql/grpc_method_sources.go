package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
)

// Read one source row per native file or uploaded descriptor set.
func (storage *Storage) ProjectProtoSources(ctx context.Context, projectID int) ([]models.GrpcProto, error) {
	var rows []models.GrpcProto
	err := storage.db.SelectContext(ctx, &rows, `SELECT DISTINCT ON (descriptor_set_id, CASE WHEN descriptor_set_id IS NULL THEN id END)
 id, project_id, service_name, proto_file FROM grpc_protos WHERE project_id=$1`, projectID)
	return rows, err
}
