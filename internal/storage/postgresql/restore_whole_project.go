package postgresql

import (
	"context"

	"github.com/jmoiron/sqlx"
)

// Freeze the delta before the first write, since writes themselves extend
// version history. Keep payloads in PostgreSQL and fetch one object at a time.
func restoreWholeProject(ctx context.Context, tx *sqlx.Tx, project int, version int64) error {
	_, err := tx.ExecContext(ctx, `CREATE TEMP TABLE supermock_restore_delta ON COMMIT DROP AS `+compareProjectVersions+
		`SELECT asset,asset_key,previous AS target FROM diff`, project, version, "", "")
	if err != nil {
		return err
	}
	var items []struct {
		Asset string
		Key   string `db:"asset_key"`
	}
	err = tx.SelectContext(ctx, &items, `SELECT asset,asset_key FROM pg_temp.supermock_restore_delta
		ORDER BY CASE
			WHEN asset IN ('rest_stub','grpc_stub','grpc_proto') AND target IS NULL THEN 0
			WHEN asset='rest_stub' THEN 1
			WHEN asset='rate_limit' AND target IS NULL THEN 2
			WHEN asset='rate_limit' AND NOT (target->>'is_default')::boolean THEN 3
			WHEN asset='rate_limit' THEN 4
			WHEN asset='grpc_descriptor' AND target IS NULL THEN 5
			WHEN asset='grpc_descriptor' THEN 6
			WHEN asset='grpc_proto' THEN 7
			ELSE 8 END,asset,asset_key`)
	if err != nil || len(items) == 0 {
		return err
	}
	const constraints = "reststubs_project_name_unique,grpc_stubs_project_name_unique,grpc_protos_project_service_unique,reststubs_project_route_unique,reststubs_rate_limit_fk"
	if _, err = tx.ExecContext(ctx, "SET CONSTRAINTS "+constraints+" DEFERRED"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "CREATE UNIQUE INDEX ON pg_temp.supermock_restore_delta(asset,asset_key)"); err != nil {
		return err
	}
	// A swap of scenario memberships can transiently reduce the reference
	// count to zero. Keep the live state of scenarios present on both sides.
	if _, err = tx.ExecContext(ctx, `CREATE TEMP TABLE supermock_restore_scenarios ON COMMIT DROP AS
		SELECT name,state FROM rest_scenarios WHERE project_id=$1 AND EXISTS
		(SELECT 1 FROM pg_temp.supermock_restore_delta WHERE asset='rest_stub') FOR UPDATE`, project); err != nil {
		return err
	}
	for _, item := range items {
		var snapshot []byte
		if err = tx.GetContext(ctx, &snapshot, "SELECT target FROM pg_temp.supermock_restore_delta WHERE asset=$1 AND asset_key=$2", item.Asset, item.Key); err != nil {
			return err
		}
		switch {
		case item.Asset == "grpc_descriptor":
			err = restoreDescriptorSnapshot(ctx, tx, project, item.Key, version, snapshot)
		case item.Asset == "grpc_stub" && snapshot != nil:
			// Serialize with ordinary gRPC writers while allowing two stored
			// matchers or names to exchange places within this transaction.
			_, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1::integer,hashtext($2::jsonb->>'path'))", project, string(snapshot))
			if err == nil {
				err = writeGrpcSnapshot(ctx, tx, project, snapshot)
			}
		default:
			err = applyVersionSnapshot(ctx, tx, project, item.Asset, item.Key, snapshot)
		}
		if err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE rest_scenarios r SET state=s.state FROM pg_temp.supermock_restore_scenarios s
		WHERE r.project_id=$1 AND r.name=s.name AND r.state IS DISTINCT FROM s.state`, project); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "SET CONSTRAINTS "+constraints+" IMMEDIATE")
	return err
}
