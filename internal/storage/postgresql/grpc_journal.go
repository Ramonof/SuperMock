package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) RecordGrpcRequest(ctx context.Context, entry models.RestRequestLog) error {
	// Keep the matched ID as a historical reference even if the stub is deleted.
	_, err := s.db.ExecContext(ctx, `INSERT INTO rest_request_logs
		(project_id,method,path,status,matched,grpc_code,grpc_reason,grpc_stub_id,request_body,request_fields)
		SELECT id,'GRPC',$2,0,$3,$4,$5,$6,$7,$8 FROM projects WHERE id=$1`,
		entry.ProjectID, entry.Path, entry.Matched, entry.GrpcCode, entry.GrpcReason, entry.GrpcStubID, entry.RequestBody, entry.RequestFields)
	return err
}
