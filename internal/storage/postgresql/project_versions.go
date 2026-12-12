package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
)

// Migration 50 captured the runtime cache revision on GraphQL rows. Project
// the editable fields when reading that history so existing version IDs stay valid.
const visibleVersionChange = `(asset <> 'graphql' OR (previous-'revision') IS DISTINCT FROM (following-'revision'))`
const readVersionChanges = `SELECT c.version_id,c.asset,c.asset_key,
	CASE WHEN c.asset='graphql' THEN c.previous-'revision' ELSE c.previous END AS previous,
	CASE WHEN c.asset='graphql' THEN c.following-'revision' ELSE c.following END AS following
	FROM project_version_changes c JOIN project_versions v ON v.id=c.version_id
	WHERE ` + visibleVersionChange + ` AND v.project_id=$1 AND ($3='' OR (asset=$3 AND asset_key=$4))`

func (s *Storage) ProjectVersions(ctx context.Context, project int, before int64, limit int) ([]models.ProjectVersion, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,created_at,actor,baseline,
		(SELECT count(*) FROM project_version_changes c WHERE c.version_id=v.id AND `+visibleVersionChange+`)
		FROM project_versions v WHERE project_id=$1 AND ($2::bigint=0 OR id<$2) ORDER BY id DESC LIMIT $3`, project, before, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.ProjectVersion{}
	for rows.Next() {
		var v models.ProjectVersion
		if err := rows.Scan(&v.ID, &v.CreatedAt, &v.Actor, &v.Baseline, &v.Count); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Fold all edits since the selected version into one change per asset. Taking
// the first and last values also handles delete/recreate and edit/revert.
const compareProjectVersions = `WITH edits AS (` + readVersionChanges + ` AND v.id>$2
), first_edit AS (
	SELECT DISTINCT ON(asset,asset_key) asset,asset_key,previous FROM edits ORDER BY asset,asset_key,version_id
), last_edit AS (
	SELECT DISTINCT ON(asset,asset_key) asset,asset_key,following FROM edits ORDER BY asset,asset_key,version_id DESC
), diff AS (
	SELECT asset,asset_key,previous,following FROM first_edit JOIN last_edit USING(asset,asset_key)
	WHERE previous IS DISTINCT FROM following
) `

const singleProjectVersion = `WITH diff AS (` + readVersionChanges + ` AND v.id=$2) `

// Binary descriptors are versioned in full but the diff API only displays their size.
const selectVersionDiff = `SELECT asset,asset_key,
	COALESCE(following->>'name',previous->>'name',following->>'service_name',previous->>'service_name',''),
	CASE WHEN previous IS NULL THEN 'created' WHEN following IS NULL THEN 'deleted' ELSE 'updated' END,
	CASE WHEN $3='' OR previous IS NULL THEN NULL WHEN asset='grpc_descriptor'
		THEN jsonb_build_object('bytes',octet_length((previous->>'contents')::bytea)) ELSE previous END,
	CASE WHEN $3='' OR following IS NULL THEN NULL WHEN asset='grpc_descriptor'
		THEN jsonb_build_object('bytes',octet_length((following->>'contents')::bytea)) ELSE following END
	FROM diff ORDER BY asset,asset_key`

func (s *Storage) ProjectVersionDiff(ctx context.Context, project int, version int64, latest bool, asset, key string) (models.VersionDiff, error) {
	result := models.VersionDiff{Changes: []models.VersionChange{}}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT (SELECT max(id) FROM project_versions WHERE project_id=$1)
		FROM project_versions WHERE project_id=$1 AND id=$2`, project, version).Scan(&result.Head)
	if err != nil {
		return result, err
	}
	query := singleProjectVersion
	if latest {
		query = compareProjectVersions
	}
	rows, err := tx.QueryContext(ctx, query+selectVersionDiff, project, version, asset, key)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var c models.VersionChange
		var before, after []byte
		if err := rows.Scan(&c.Asset, &c.Key, &c.Name, &c.Action, &before, &after); err != nil {
			return result, err
		}
		c.Before, c.After = before, after
		result.Changes = append(result.Changes, c)
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if asset != "" && len(result.Changes) == 0 {
		return result, sql.ErrNoRows
	}
	return result, tx.Commit()
}
