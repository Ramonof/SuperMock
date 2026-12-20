package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

const restVersionFields = `name,created_at,path,method,type,response_body,response_status,response_headers,
	response_sequence,query_params,response_delay_ms,delay_distribution,chunked_delay,fault,rate_limit_name,priority,request_conditions,openapi_source_key,openapi_source_hash,openapi_group_key`

// Populate only editable fields from the stored snapshot. PostgreSQL defaults
// initialize a recreated sequence, and existing rows retain their request-log links.
const restoreRestPrefix = `WITH snapshot AS (
	SELECT * FROM jsonb_populate_record(NULL::reststubs, $2::jsonb)
) INSERT INTO reststubs (project_id,id,`

func restoreRestSuffix(fields string) string {
	return ` FROM snapshot
	ON CONFLICT (id) DO UPDATE SET (` + fields + `) =
		(SELECT ` + fields + ` FROM snapshot),
	response_sequence_index = CASE WHEN reststubs.response_sequence IS DISTINCT FROM EXCLUDED.response_sequence
		THEN 0 ELSE reststubs.response_sequence_index END
	WHERE reststubs.project_id=EXCLUDED.project_id`
}

// Older snapshots have no UUID. Omit the column on insert so that a
// migrated database supplies its default and pre-106 restores still work.
func restoreRestQuery(snapshot []byte) (string, error) {
	var identity struct {
		UUID      string `json:"mapping_uuid"`
		Temporary *bool  `json:"mapping_temporary"`
	}
	if err := json.Unmarshal(snapshot, &identity); err != nil {
		return "", err
	}
	editable := restVersionFields
	if identity.Temporary != nil {
		editable = "mapping_temporary," + editable
	}
	fields := editable
	if identity.UUID != "" {
		fields = "mapping_uuid," + fields
	}
	return restoreRestPrefix + fields + ") SELECT $1,id," + fields + restoreRestSuffix(editable), nil
}

// Only these schema-defined identifiers may be interpolated into restore SQL.
var versionSettings = map[string]struct{ table, columns string }{
	"chaos":            {"project_chaos", "settings"},
	"delay":            {"project_response_delays", "distribution"},
	"state_settings":   {"project_state_settings", "default_context_expression"},
	"journal_settings": {"project_journal_capture", "record_bodies,header_names,query_names,cookie_names,record_url,record_origin,include_binary_bodies,record_webhook_traffic,record_expression_output,record_client_ip,record_responses"},
	"graphql":          {"project_graphql_schemas", "document,generation,validation_mode,record_calls,federated"},
	"openapi":          {"project_openapi_contracts", "document,validate_responses,mode,generate_stubs,generate_document,generate_defaults,public_documentation,portal_oidc"},
}

func applyVersionSnapshot(ctx context.Context, tx *sqlx.Tx, project int, asset, key string, snapshot []byte) error {
	if asset == "grpc_stub" {
		return restoreGrpcStub(ctx, tx, project, key, snapshot)
	}
	if asset == "grpc_proto" {
		return restoreProtoSnapshot(ctx, tx, project, key, snapshot)
	}
	if asset == "rate_limit" {
		return restoreRateLimit(ctx, tx, project, key, snapshot)
	}
	if setting, ok := versionSettings[asset]; ok {
		if key != "project" {
			return sql.ErrNoRows
		}
		if snapshot == nil {
			_, err := tx.ExecContext(ctx, "DELETE FROM "+setting.table+" WHERE project_id=$1", project)
			return err
		}
		payload := "$2::jsonb"
		if asset == "journal_settings" {
			// Fill settings introduced after the saved version with their original defaults.
			payload = `('{"record_webhook_traffic":false,"record_expression_output":false,"record_client_ip":false,"record_responses":false}'::jsonb || $2::jsonb)`
		}
		if asset == "openapi" {
			// Restoring a version must never publish a historical contract implicitly.
			payload = `('{"generate_stubs":false,"generate_document":false,"generate_defaults":false,"portal_oidc":false}'::jsonb || $2::jsonb || '{"public_documentation":false}'::jsonb)`
		}
		query := "WITH snapshot AS (SELECT * FROM jsonb_populate_record(NULL::" + setting.table + "," + payload + ")) " +
			"INSERT INTO " + setting.table + " (project_id," + setting.columns + ") SELECT $1," + setting.columns + " FROM snapshot " +
			"ON CONFLICT (project_id) DO UPDATE SET (" + setting.columns + ")=(SELECT " + setting.columns + " FROM snapshot)"
		if asset == "graphql" || asset == "openapi" {
			// Compiled validators key their cache by revision. Replacing the
			// contract must allocate a fresh revision even for an old document.
			query += ",revision=EXCLUDED.revision WHERE (to_jsonb(" + setting.table + ")-'project_id'-'revision') IS DISTINCT FROM (" + payload + "-'revision')"
		}
		_, err := tx.ExecContext(ctx, query, project, string(snapshot))
		return err
	}
	if asset != "rest_stub" {
		return sql.ErrNoRows
	}
	if snapshot == nil {
		_, err := tx.ExecContext(ctx, "DELETE FROM reststubs WHERE project_id=$1 AND id=$2", project, key)
		return err
	}
	query, err := restoreRestQuery(snapshot)
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, query, project, string(snapshot))
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return storage.ErrConflict
	}
	return err
}

func restoreRateLimit(ctx context.Context, tx *sqlx.Tx, project int, name string, snapshot []byte) error {
	if snapshot != nil {
		_, err := tx.ExecContext(ctx, `INSERT INTO rest_rate_limits AS r(project_id,name,rate,unit,burst,is_default)
			SELECT $1,name,rate,unit,burst,is_default FROM jsonb_populate_record(NULL::rest_rate_limits,$2::jsonb)`+updateRateLimitOnConflict, project, string(snapshot))
		return err
	}
	// A single-asset restore must preserve bindings on existing stubs. Take
	// the row lock before checking references so a concurrent FK insert waits.
	var locked string
	err := tx.GetContext(ctx, &locked, "SELECT name FROM rest_rate_limits WHERE project_id=$1 AND name=$2 FOR UPDATE", project, name)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM rest_rate_limits WHERE project_id=$1 AND name=$2 AND NOT EXISTS
		(SELECT 1 FROM reststubs WHERE project_id=$1 AND rate_limit_name=$2)`, project, name)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count == 0 {
		return storage.ErrConflict
	}
	return err
}

func (s *Storage) RestoreVersionAsset(ctx context.Context, project int, version int64, request models.VersionRestore) (int64, error) {
	tx, err := s.beginAuditedChange(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1735290731,$1::integer)", project); err != nil {
		return 0, err
	}
	var head int64
	err = tx.GetContext(ctx, &head, `SELECT (SELECT max(id) FROM project_versions WHERE project_id=$1)
		FROM project_versions WHERE project_id=$1 AND id=$2`, project, version)
	if err != nil {
		return 0, err
	}
	if head != request.Head {
		return 0, storage.ErrConflict
	}
	if request.Scope == "project" {
		err = restoreWholeProject(ctx, tx, project, version)
	} else {
		err = restoreSelectedAsset(ctx, tx, project, version, head, request)
	}
	if err != nil {
		var pg *pq.Error
		if errors.As(err, &pg) && (pg.Code.Class() == "23" || pg.Code == "40P01") {
			return 0, storage.ErrConflict
		}
		return 0, err
	}
	if err := tx.GetContext(ctx, &head, "SELECT max(id) FROM project_versions WHERE project_id=$1", project); err != nil {
		return 0, err
	}
	return head, tx.Commit()
}

func restoreSelectedAsset(ctx context.Context, tx *sqlx.Tx, project int, version, head int64, request models.VersionRestore) error {
	query := singleProjectVersion
	if request.Compare == "latest" {
		query = compareProjectVersions
	}
	var snapshot []byte
	err := tx.QueryRowContext(ctx, query+`SELECT CASE WHEN $5='before' THEN previous ELSE following END
		FROM diff`, project, version, request.Asset, request.Key, request.Side).Scan(&snapshot)
	if err != nil {
		return err
	}
	if request.Asset == "grpc_descriptor" {
		cutoff := version
		if request.Compare == "latest" && request.Side == "after" {
			cutoff = head
		}
		if request.Compare == "" && request.Side == "before" {
			cutoff = version - 1
		}
		err = restoreDescriptorSnapshot(ctx, tx, project, request.Key, cutoff, snapshot)
	} else {
		err = applyVersionSnapshot(ctx, tx, project, request.Asset, request.Key, snapshot)
	}
	return err
}
