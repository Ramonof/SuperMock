package postgresql

import (
	"context"

	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
)

func restoreProtoSnapshot(ctx context.Context, tx *sqlx.Tx, project int, key string, snapshot []byte) error {
	if snapshot == nil {
		_, err := tx.ExecContext(ctx, "DELETE FROM grpc_protos WHERE project_id=$1 AND id=$2", project, key)
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO grpc_protos AS p(id,project_id,service_name,created_at,proto_file,descriptor_set_id)
		SELECT x.id,$1,x.service_name,x.created_at,x.proto_file,x.descriptor_set_id
		FROM jsonb_populate_record(NULL::grpc_protos,$2::jsonb) x
		WHERE x.descriptor_set_id IS NULL OR EXISTS (SELECT 1 FROM grpc_descriptor_sets WHERE id=x.descriptor_set_id AND project_id=$1)
		ON CONFLICT (id) DO UPDATE SET service_name=EXCLUDED.service_name,created_at=EXCLUDED.created_at,
			proto_file=EXCLUDED.proto_file,descriptor_set_id=EXCLUDED.descriptor_set_id
		WHERE p.project_id=EXCLUDED.project_id`, project, string(snapshot))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return storage.ErrConflict
	}
	return err
}
