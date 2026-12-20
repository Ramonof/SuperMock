package postgresql

import (
	"context"
	"crypto/sha256"
	"encoding/json"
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

type ownedStub struct {
	Group string `db:"example_group"`
	ID    int    `db:"id"`
	Key   string `db:"openapi_source_key"`
	Name  string `db:"name"`
	Hash  string `db:"openapi_source_hash"`
}

func syncOpenAPIStubs(ctx context.Context, tx *sqlx.Tx, project int, document string, stubs []models.RestStub) error {
	// Two generated operations may exchange routes in a single document edit.
	if _, err := tx.ExecContext(ctx, "SET CONSTRAINTS reststubs_project_name_unique,reststubs_project_route_unique DEFERRED"); err != nil {
		return err
	}
	var owned []ownedStub
	if err := tx.SelectContext(ctx, &owned, "SELECT id,name,openapi_source_key,openapi_source_hash,COALESCE(openapi_group_key,'') AS example_group FROM reststubs WHERE project_id=$1 AND openapi_source_key IS NOT NULL FOR UPDATE", project); err != nil {
		return err
	}
	current := make(map[string]ownedStub, len(owned))
	usedNames := make(map[string]string, len(owned))
	for _, row := range owned {
		current[row.Key] = row
		usedNames[row.Name] = row.Key
	}
	renamed, err := renamedOpenAPIExamples(ctx, tx, current, stubs)
	if err != nil {
		return err
	}
	documentHash := fmt.Sprintf("%x", sha256.Sum256([]byte(document)))
	for _, stub := range stubs {
		if stub.OpenAPISourceKey == nil {
			return errors.New("generated OpenAPI stub missing its source key")
		}
		stub.ProjectId = project
		key := *stub.OpenAPISourceKey
		source := current[key]
		if previous, ok := renamed[key]; ok {
			source = previous
			usedNames[source.Name] = key
		}
		hash := documentHash
		if stub.RequestConditions != nil && stub.RequestConditions.PreferredMedia != nil {
			hash = "preferred-media-v1:" + documentHash
		}
		if stub.RequestConditions != nil && stub.RequestConditions.OpenAPIRequestError != nil {
			// An unchanged document written by the former generator can still have
			// ordinary, unconditional error responses. Upgrade it on the next save.
			hash = "request-error-v1:" + documentHash
			var err error
			source, err = reconcileErrorExamples(ctx, tx, current, source, &stub, hash)
			if err != nil {
				return err
			}
			if source.ID != 0 {
				usedNames[source.Name] = key
			}
		}
		if source.ID != 0 && source.Key == key && source.Hash == hash {
			if stub.OpenAPIGroupKey != nil && source.Group != *stub.OpenAPIGroupKey {
				if _, err := tx.ExecContext(ctx, "UPDATE reststubs SET openapi_group_key=$1 WHERE id=$2", *stub.OpenAPIGroupKey, source.ID); err != nil {
					return err
				}
			}
			continue
		}
		if owner, used := usedNames[stub.Name]; used && owner != key {
			stub.Name = fmt.Sprintf("%s [%.12s]", stub.Name, key)
		}
		usedNames[stub.Name] = key
		stub.ID = source.ID
		// Retained operations may already serve these exact request conditions.
		// Only generated rows participate. A manual route collision fails the save.
		query, args, err := tx.BindNamed(`SELECT priority FROM reststubs WHERE project_id=:project_id AND path=:path AND method=:method
			AND query_params=:query_params AND (request_conditions - 'metadata')=(COALESCE(:request_conditions,CAST('{}' AS jsonb)) - 'metadata')
			AND openapi_source_key IS NOT NULL AND id<>:id AND priority>=COALESCE(:priority,5) ORDER BY priority`, &stub)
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
		if source.ID != 0 {
			_, err := tx.NamedExecContext(ctx, updateRestStub+`, openapi_source_key=:openapi_source_key, openapi_source_hash=:openapi_source_hash, openapi_group_key=:openapi_group_key, response_sequence_index=CASE WHEN response_sequence IS DISTINCT FROM :response_sequence THEN 0 ELSE response_sequence_index END
				WHERE project_id=:project_id AND id=:id`, &stub)
			if err != nil {
				return err
			}
			continue
		}
		const insertGenerated = "INSERT INTO reststubs (" + restStubColumns + ",openapi_source_key,openapi_source_hash,openapi_group_key) VALUES (" + restStubValues + ",:openapi_source_key,:openapi_source_hash,:openapi_group_key)"
		if _, err := tx.NamedExecContext(ctx, insertGenerated, &stub); err != nil {
			return err
		}
	}
	return nil
}

// Reuse a previously generated row when several named examples now map to one
// error outcome. Other historical examples keep their IDs and contents, but
// must no longer serve requests that satisfy the updated request schema.
func reconcileErrorExamples(ctx context.Context, tx *sqlx.Tx, owned map[string]ownedStub, source ownedStub, stub *models.RestStub, hash string) (ownedStub, error) {
	var historical []int
	for _, key := range stub.RequestConditions.OpenAPIRequestError.PreviousExampleKeys {
		row, ok := owned[key]
		if !ok || row.ID == source.ID {
			continue
		}
		if source.ID == 0 {
			source = row
		} else if row.Hash != hash {
			historical = append(historical, row.ID)
		}
	}
	if len(historical) == 0 {
		return source, nil
	}
	rule, err := json.Marshal(stub.RequestConditions.OpenAPIRequestError)
	if err != nil {
		return source, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE reststubs SET request_conditions=jsonb_set(request_conditions,'{openAPIRequestError}',$1::jsonb),
		openapi_source_hash=$2 WHERE project_id=$3 AND id=ANY($4) AND openapi_source_key IS NOT NULL`, string(rule), hash, stub.ProjectId, pq.Array(historical))
	return source, err
}
