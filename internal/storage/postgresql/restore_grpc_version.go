package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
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

const descriptorPackagesAtVersion = `WITH latest AS (
		SELECT DISTINCT ON (c.asset_key) c.following FROM project_version_changes c JOIN project_versions v ON v.id=c.version_id
		WHERE v.project_id=$1 AND c.asset='grpc_proto' AND v.id<=$2 ORDER BY c.asset_key,v.id DESC
	) SELECT (following->>'id')::integer AS id,following AS snapshot FROM latest
	WHERE following->>'descriptor_set_id'=$3`

func restoreDescriptorSnapshot(ctx context.Context, tx *sqlx.Tx, project int, key string, cutoff int64, snapshot []byte) error {
	id, err := strconv.Atoi(key)
	if err != nil {
		return err
	}
	var active int
	err = tx.GetContext(ctx, &active, "SELECT id FROM grpc_descriptor_sets WHERE project_id=$1 FOR UPDATE", project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if snapshot == nil && active != id {
		return nil
	}
	if active != 0 && (snapshot == nil || active != id) {
		// Deleting a set also deletes its package registrations. Do not
		// cascade across projects if an older database has a misplaced link.
		res, err := tx.ExecContext(ctx, `DELETE FROM grpc_descriptor_sets WHERE id=$1 AND project_id=$2
			AND NOT EXISTS (SELECT 1 FROM grpc_protos WHERE descriptor_set_id=$1 AND project_id IS DISTINCT FROM $2)`, active, project)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return storage.ErrConflict
		}
	}
	if snapshot == nil {
		return nil
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO grpc_descriptor_sets AS d(id,project_id,contents)
		SELECT id,$1,contents FROM jsonb_populate_record(NULL::grpc_descriptor_sets,$2::jsonb)
		ON CONFLICT(id) DO UPDATE SET contents=EXCLUDED.contents WHERE d.project_id=EXCLUDED.project_id`, project, string(snapshot))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storage.ErrConflict
	}

	// The binary and the lookup row for each service package form one
	// definition. Recover their original IDs at the selected side of history.
	var packages []struct {
		ID       int    `db:"id"`
		Snapshot []byte `db:"snapshot"`
	}
	err = tx.SelectContext(ctx, &packages, descriptorPackagesAtVersion, project, cutoff, key)
	if err != nil {
		return err
	}
	ids := make([]int, 0, len(packages))
	for _, p := range packages {
		ids = append(ids, p.ID)
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM grpc_protos WHERE project_id=$1 AND descriptor_set_id=$2 AND NOT(id=ANY($3))", project, id, pq.Array(ids)); err != nil {
		return err
	}
	for _, p := range packages {
		if err := restoreProtoSnapshot(ctx, tx, project, strconv.Itoa(p.ID), p.Snapshot); err != nil {
			return err
		}
	}
	return nil
}
