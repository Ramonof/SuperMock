package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func restoreGrpcStub(ctx context.Context, tx *sqlx.Tx, project int, key string, snapshot []byte) error {
	if snapshot == nil {
		_, err := tx.ExecContext(ctx, "DELETE FROM grpc_stubs WHERE project_id=$1 AND id=$2", project, key)
		return err
	}
	var stub models.GrpcStub
	if err := json.Unmarshal(snapshot, &stub); err != nil {
		return err
	}
	stub.ProjectId = project
	method := protoreflect.FullName(stub.Path)
	if !method.IsValid() || method.Parent() == "" {
		return storage.ErrConflict
	}
	var source string
	var descriptor []byte
	err := tx.QueryRowContext(ctx, `SELECT p.proto_file,d.contents FROM grpc_protos p
		LEFT JOIN grpc_descriptor_sets d ON d.id=p.descriptor_set_id AND d.project_id=p.project_id
		WHERE p.project_id=$1 AND p.service_name=$2`, project, string(method.Parent().Parent())).Scan(&source, &descriptor)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	var schema *grpcschema.Schema
	if source == "" {
		schema, err = grpcschema.Parse(descriptor)
	} else {
		schema, err = grpcschema.Load(ctx, models.GrpcProto{ProtoFile: source}, nil)
	}
	if err != nil || schema.ValidateStub(stub) != nil {
		return storage.ErrConflict
	}
	if err := lockGrpcMatcher(ctx, tx, stub, true); err != nil {
		return err
	}
	return writeGrpcSnapshot(ctx, tx, project, snapshot)
}

// A whole-project restore replays the recorded stub even when the historical
// project deliberately had a stub for a method missing from its active schema.
func writeGrpcSnapshot(ctx context.Context, tx *sqlx.Tx, project int, snapshot []byte) error {
	res, err := tx.ExecContext(ctx, `INSERT INTO grpc_stubs AS g (id,project_id,name,created_at,path,response_body,status_code,status_reason,request_matcher,response_template)
		SELECT id,$1,name,created_at,path,response_body,status_code,status_reason,request_matcher,response_template
		FROM jsonb_populate_record(NULL::grpc_stubs,$2::jsonb)
		ON CONFLICT (id) DO UPDATE SET name=EXCLUDED.name,created_at=EXCLUDED.created_at,path=EXCLUDED.path,response_body=EXCLUDED.response_body,
			status_code=EXCLUDED.status_code,status_reason=EXCLUDED.status_reason,request_matcher=EXCLUDED.request_matcher,response_template=EXCLUDED.response_template
		WHERE g.project_id=EXCLUDED.project_id`, project, string(snapshot))
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err == nil && count == 0 {
		return storage.ErrConflict
	}
	return err
}
