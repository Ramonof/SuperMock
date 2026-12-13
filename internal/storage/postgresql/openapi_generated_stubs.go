package postgresql

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func openAPIStubWriteError(err error) error {
	if rateLimitForeignKeyError(err) {
		return models.ErrUnknownRateLimit
	}
	var pg *pq.Error
	if errors.As(err, &pg) && (pg.Code == "23505" || pg.Code == "23P01") {
		return storage.ErrOpenAPIStubConflict
	}
	return err
}

func syncOpenAPIStubs(ctx context.Context, tx *sqlx.Tx, project int, document string, stubs []models.RestStub) error {
	// Two generated operations may exchange routes in a single document edit.
	if _, err := tx.ExecContext(ctx, "SET CONSTRAINTS reststubs_project_name_unique,reststubs_project_route_unique DEFERRED"); err != nil {
		return err
	}
	type ownedStub struct {
		ID   int    `db:"id"`
		Key  string `db:"openapi_source_key"`
		Name string `db:"name"`
		Hash string `db:"openapi_source_hash"`
	}
	var owned []ownedStub
	if err := tx.SelectContext(ctx, &owned, "SELECT id,name,openapi_source_key,openapi_source_hash FROM reststubs WHERE project_id=$1 AND openapi_source_key IS NOT NULL FOR UPDATE", project); err != nil {
		return err
	}
	current := make(map[string]ownedStub, len(owned))
	usedNames := make(map[string]string, len(owned))
	for _, row := range owned {
		current[row.Key] = row
		usedNames[row.Name] = row.Key
	}
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(document)))
	for _, stub := range stubs {
		if stub.OpenAPISourceKey == nil {
			return errors.New("generated OpenAPI stub missing its source key")
		}
		key := *stub.OpenAPISourceKey
		source, exists := current[key]
		if exists && source.Hash == hash {
			continue
		}
		if owner, used := usedNames[stub.Name]; used && owner != key {
			stub.Name = fmt.Sprintf("%s [%.12s]", stub.Name, key)
		}
		usedNames[stub.Name] = key
		stub.ProjectId = project
		// Retained operations may already serve these exact request conditions.
		// Only generated rows participate. A manual route collision fails the save.
		query, args, err := tx.BindNamed(`SELECT priority FROM reststubs WHERE project_id=:project_id AND path=:path AND method=:method
			AND query_params=:query_params AND request_conditions=COALESCE(:request_conditions,CAST('{}' AS jsonb))
			AND openapi_source_key IS NOT NULL AND openapi_source_key<>:openapi_source_key AND priority>=COALESCE(:priority,5) ORDER BY priority`, &stub)
		if err != nil {
			return err
		}
		var priorities []int32
		if err = tx.SelectContext(ctx, &priorities, query, args...); err != nil {
			return err
		}
		priority := stub.EffectivePriority()
		for _, taken := range priorities {
			if taken != priority {
				break
			}
			if taken == math.MaxInt32 {
				return storage.ErrOpenAPIStubConflict
			}
			priority++
		}
		stub.Priority = &priority
		stub.OpenAPISourceHash = &hash
		if exists {
			stub.ID = source.ID
			_, err := tx.NamedExecContext(ctx, updateRestStub+`, openapi_source_hash=:openapi_source_hash, response_sequence_index=CASE WHEN response_sequence IS DISTINCT FROM :response_sequence THEN 0 ELSE response_sequence_index END
				WHERE project_id=:project_id AND id=:id`, &stub)
			if err != nil {
				return err
			}
			continue
		}
		const insertGenerated = "INSERT INTO reststubs (" + restStubColumns + ",openapi_source_key,openapi_source_hash) VALUES (" + restStubValues + ",:openapi_source_key,:openapi_source_hash)"
		if _, err := tx.NamedExecContext(ctx, insertGenerated, &stub); err != nil {
			return err
		}
	}
	return nil
}
