package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Serialize writers for each project and RPC. Use a separate statement after
// the lock so READ COMMITTED sees the previous writer's committed row.
func (s *Storage) writeGrpcStub(ctx context.Context, stub models.GrpcStub, update bool) (models.GrpcStub, error) {
	tx, err := s.beginAuditedChange(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return stub, err
	}
	defer tx.Rollback()
	if err := lockGrpcMatcher(ctx, tx, stub, update); err != nil {
		return stub, err
	}
	stub, err = writeGrpcRow(ctx, tx, stub, update)
	if err != nil {
		return stub, err
	}
	return stub, tx.Commit()
}

func writeGrpcRow(ctx context.Context, tx *sqlx.Tx, stub models.GrpcStub, update bool) (models.GrpcStub, error) {
	var err error
	if update {
		err = tx.QueryRowContext(ctx, "UPDATE grpc_stubs SET name=$1,path=$2,response_body=$3,status_code=$4,status_reason=$5,request_matcher=$8,response_template=$9 WHERE id=$6 AND project_id=$7 RETURNING created_at", stub.Name, stub.Path, stub.ResponseBody, stub.StatusCode, stub.StatusReason, stub.ID, stub.ProjectId, stub.RequestMatcher, stub.ResponseTemplate).Scan(&stub.CreatedAt)
	} else {
		err = tx.QueryRowContext(ctx, "INSERT INTO grpc_stubs (name,project_id,created_at,path,response_body,status_code,status_reason,request_matcher,response_template) VALUES ($1,$2,CURRENT_TIMESTAMP,$3,$4,$5,$6,$7,$8) RETURNING id,created_at", stub.Name, stub.ProjectId, stub.Path, stub.ResponseBody, stub.StatusCode, stub.StatusReason, stub.RequestMatcher, stub.ResponseTemplate).Scan(&stub.ID, &stub.CreatedAt)
	}
	if err != nil {
		var pe *pq.Error
		if errors.As(err, &pe) && pe.Code == "23505" {
			return stub, storage.ErrConflict
		}
		return stub, err
	}
	return stub, nil
}

func lockGrpcMatcher(ctx context.Context, tx *sqlx.Tx, stub models.GrpcStub, update bool) error {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1::integer, hashtext($2))", stub.ProjectId, stub.Path); err != nil {
		return err
	}
	var duplicate bool
	if err := tx.GetContext(ctx, &duplicate, "SELECT EXISTS (SELECT 1 FROM grpc_stubs WHERE project_id=$1 AND path=$2 AND request_matcher IS NOT DISTINCT FROM $5::jsonb AND (NOT $3::boolean OR id<>$4))", stub.ProjectId, stub.Path, update, stub.ID, stub.RequestMatcher); err != nil {
		return err
	}
	if duplicate {
		return storage.ErrConflict
	}
	return nil
}
