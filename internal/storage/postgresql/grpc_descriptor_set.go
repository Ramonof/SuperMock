package postgresql

import (
	"context"
	"errors"

	"SuperStub/internal/grpcschema"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func (storage *Storage) DescriptorForProto(ctx context.Context, id int) ([]byte, error) {
	var data []byte
	err := storage.db.GetContext(ctx, &data, `SELECT d.contents FROM grpc_descriptor_sets d JOIN grpc_protos p ON p.descriptor_set_id=d.id WHERE p.id=$1`, id)
	return data, err
}

// Return NULL on a cache hit, avoiding a transfer of up to 16 MiB per RPC.
func (storage *Storage) ChangedDescriptor(ctx context.Context, id int, digest []byte) ([]byte, error) {
	var data []byte
	err := storage.db.QueryRowContext(ctx, `SELECT CASE WHEN f.digest=$2 THEN NULL ELSE d.contents END
		FROM grpc_protos p JOIN grpc_descriptor_sets d ON d.id=p.descriptor_set_id
		JOIN grpc_descriptor_fingerprints f ON f.descriptor_id=d.id WHERE p.id=$1`, id, digest).Scan(&data)
	return data, err
}

func (storage *Storage) ReplaceDescriptorSet(ctx context.Context, projectID int, data []byte, packages []string) error {
	tx, err := storage.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int
	if err := tx.GetContext(ctx, &id, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", projectID); err != nil {
		return err
	}
	if err = replaceDescriptorTx(ctx, tx, projectID, data, packages); err != nil {
		return err
	}
	return tx.Commit()
}

func replaceDescriptorTx(ctx context.Context, tx *sqlx.Tx, projectID int, data []byte, packages []string) error {
	var id int
	if _, err := tx.ExecContext(ctx, "DELETE FROM grpc_descriptor_sets WHERE project_id=$1", projectID); err != nil {
		return err
	}
	if err := tx.GetContext(ctx, &id, "INSERT INTO grpc_descriptor_sets(project_id,contents) VALUES ($1,$2) RETURNING id", projectID, data); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO grpc_protos(project_id, service_name, proto_file, descriptor_set_id)
 SELECT $1, package, '', $2 FROM unnest($3::text[]) AS package`, projectID, id, pq.Array(packages))
	var pgErr *pq.Error
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return grpcschema.ErrPackageConflict
	}
	return err
}
