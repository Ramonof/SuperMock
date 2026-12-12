package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

// Serialize writers for each project and RPC. Use a separate statement after
// the lock so READ COMMITTED sees the previous writer's committed row.
func (s *Storage) writeGrpcStub(ctx context.Context, stub models.GrpcStub, update bool) (models.GrpcStub, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return stub, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1::integer, hashtext($2))", stub.ProjectId, stub.Path); err != nil {
		return stub, err
	}
	var duplicate bool
	if err = tx.GetContext(ctx, &duplicate, "SELECT EXISTS (SELECT 1 FROM grpc_stubs WHERE project_id=$1 AND path=$2 AND (NOT $3::boolean OR id<>$4))", stub.ProjectId, stub.Path, update, stub.ID); err != nil {
		return stub, err
	}
	if duplicate {
		return stub, storage.ErrConflict
	}
	if update {
		err = tx.QueryRowContext(ctx, "UPDATE grpc_stubs SET name=$1,path=$2,response_body=$3 WHERE id=$4 AND project_id=$5 RETURNING created_at", stub.Name, stub.Path, stub.ResponseBody, stub.ID, stub.ProjectId).Scan(&stub.CreatedAt)
	} else {
		err = tx.QueryRowContext(ctx, "INSERT INTO grpc_stubs (name,project_id,created_at,path,response_body) VALUES ($1,$2,CURRENT_TIMESTAMP,$3,$4) RETURNING id,created_at", stub.Name, stub.ProjectId, stub.Path, stub.ResponseBody).Scan(&stub.ID, &stub.CreatedAt)
	}
	if err != nil {
		var pe *pq.Error
		if errors.As(err, &pe) && pe.Code == "23505" {
			return stub, storage.ErrConflict
		}
		return stub, err
	}
	return stub, tx.Commit()
}
