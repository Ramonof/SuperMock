package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) GrpcStubsForMethod(ctx context.Context, project int, path string) ([]models.GrpcStub, error) {
	var stubs []models.GrpcStub
	err := s.db.SelectContext(ctx, &stubs, `SELECT * FROM grpc_stubs WHERE project_id=$1 AND path=$2
		ORDER BY (request_matcher IS NULL), id`, project, path)
	return stubs, err
}
