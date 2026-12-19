package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"math"
	"sort"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Take the same locks as ordinary matcher writers, in a fixed order and
// before the project FK lock. No concurrent insert can pass a uniqueness
// check against the old set and then commit a duplicate in the new set.
func lockWireMethods(ctx context.Context, tx *sqlx.Tx, project int, bundle *models.WireGRPC) error {
	if bundle == nil {
		return nil
	}
	paths := make([]string, len(bundle.Stubs))
	for i, stub := range bundle.Stubs {
		paths[i] = stub.Path
	}
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock($1::integer,k)
 FROM (SELECT DISTINCT hashtext(p) k FROM unnest($2::text[]) p ORDER BY 1) methods`, project, pq.Array(paths))
	return err
}

type wireDescriptor []byte

func (d wireDescriptor) DescriptorForProto(context.Context, int) ([]byte, error) { return d, nil }

// Export through the same canonicalization used by /grpc/descriptor-set,
// without leaving the transaction or loading a binary once per package.
func wireGRPCSnapshot(ctx context.Context, tx *sqlx.Tx, project int) ([]byte, []models.GrpcStub, error) {
	var records []models.GrpcProto
	if err := tx.SelectContext(ctx, &records, `SELECT id, project_id, service_name, proto_file FROM grpc_protos
 WHERE project_id=$1 AND descriptor_set_id IS NULL ORDER BY id FOR UPDATE`, project); err != nil {
		return nil, nil, err
	}
	var data []byte
	err := tx.GetContext(ctx, &data, "SELECT contents FROM grpc_descriptor_sets WHERE project_id=$1 FOR UPDATE", project)
	if err == nil {
		records = append(records, models.GrpcProto{})
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	descriptor, err := grpcschema.ProjectDescriptorSet(ctx, records, wireDescriptor(data))
	if err != nil {
		return nil, nil, err
	}
	var stubs []models.GrpcStub
	if err = tx.SelectContext(ctx, &stubs, "SELECT * FROM grpc_stubs WHERE project_id=$1 ORDER BY id FOR UPDATE", project); err != nil {
		return nil, nil, err
	}
	return descriptor, stubs, nil
}

func applyWireGRPC(ctx context.Context, tx *sqlx.Tx, project int, bundle *models.WireGRPC, create bool) error {
	if bundle == nil {
		return nil
	}
	descriptor, current, err := wireGRPCSnapshot(ctx, tx, project)
	if err != nil {
		return err
	}
	if !create {
		tag, err := grpcschema.ProjectTag(descriptor, current)
		if err != nil {
			return err
		}
		if tag != bundle.IfMatch {
			return grpcschema.ErrVersionChanged
		}
	}
	if !bytes.Equal(descriptor, bundle.Descriptor) {
		schema, err := grpcschema.Parse(bundle.Descriptor)
		if err != nil {
			return err
		}
		if err = replaceDescriptorTx(ctx, tx, project, bundle.Descriptor, schema.Packages); err != nil {
			return err
		}
		// Do not silently merge a changed descriptor with unrelated native
		// sources, or delete separately uploaded source files.
		expected, err := schema.DescriptorSet()
		if err != nil {
			return err
		}
		combined, _, err := wireGRPCSnapshot(ctx, tx, project)
		if err != nil || !bytes.Equal(expected, combined) {
			return grpcschema.ErrPackageConflict
		}
		descriptor = combined
	}
	// IDs from another project must never be reused. Retain IDs by name when
	// that preserves ordering. New rules are appended in local playback order.
	next := append([]models.GrpcStub(nil), bundle.Stubs...)
	sort.SliceStable(next, func(i, j int) bool { return next[i].ID < next[j].ID })
	existing := map[string]int{}
	for _, s := range current {
		existing[s.Name] = s.ID
	}
	last := 0
	for i := range next {
		id := existing[next[i].Name]
		if id > last {
			next[i].ID = id
			delete(existing, next[i].Name)
			last = id
		} else {
			next[i].ID = 0
			last = math.MaxInt
		}
		next[i].ProjectId = project
	}
	for _, id := range existing {
		if _, err = tx.ExecContext(ctx, "DELETE FROM grpc_stubs WHERE project_id=$1 AND id=$2", project, id); err != nil {
			return err
		}
	}
	for _, s := range next {
		if _, err = writeGrpcRow(ctx, tx, s, s.ID != 0); err != nil {
			return err
		}
	}
	var duplicate bool
	if err = tx.GetContext(ctx, &duplicate, `SELECT EXISTS(SELECT 1 FROM grpc_stubs WHERE project_id=$1
 GROUP BY path, request_matcher HAVING count(*)>1)`, project); err != nil {
		return err
	}
	if duplicate {
		return storage.ErrConflict
	}
	var saved []models.GrpcStub
	if err = tx.SelectContext(ctx, &saved, "SELECT * FROM grpc_stubs WHERE project_id=$1 ORDER BY id", project); err != nil {
		return err
	}
	bundle.SavedTag, err = grpcschema.ProjectTag(descriptor, saved)
	return err
}
