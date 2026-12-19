package postgresql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Capture legacy group membership under the old contract's row lock. The caller's
// revision check and all writes remain in the same transaction.
func backfillOpenAPIExampleGroups(ctx context.Context, tx *sqlx.Tx, project int, groupsFor func(string) (map[string]string, error)) error {
	var previous string
	err := tx.GetContext(ctx, &previous, `SELECT document FROM project_openapi_contracts WHERE project_id=$1 AND EXISTS
		(SELECT 1 FROM reststubs WHERE project_id=$1 AND openapi_source_key IS NOT NULL AND openapi_group_key IS NULL
		AND NOT (request_conditions ? 'openAPIRequestError')) FOR UPDATE`, project)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	groups, err := groupsFor(previous)
	if err != nil {
		return err
	}
	if len(groups) == 0 {
		return nil
	}
	data, err := json.Marshal(groups)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE reststubs SET openapi_group_key=$2::jsonb ->> openapi_source_key
		WHERE project_id=$1 AND openapi_group_key IS NULL AND openapi_source_key IS NOT NULL AND $2::jsonb ? openapi_source_key`, project, string(data))
	return err
}

type exampleBody struct {
	Type string
	Body string `db:"response_body"`
}

func (b exampleBody) fingerprint() [32]byte {
	body := b.Body
	if b.Type == "json" && json.Valid([]byte(body)) {
		var value any
		decoder := json.NewDecoder(strings.NewReader(body))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err == nil {
			if canonical, err := json.Marshal(value); err == nil {
				body = string(canonical)
			}
		}
	}
	return sha256.Sum256([]byte(b.Type + "\x00" + body))
}

// Exact example names are reserved first. Only unambiguous one-to-one matches
// can change a source key. A retired route or a manual stub cannot be adopted.
func renamedOpenAPIExamples(ctx context.Context, tx *sqlx.Tx, owned map[string]ownedStub, stubs []models.RestStub) (map[string]ownedStub, error) {
	targets := map[string][]models.RestStub{}
	present := map[string]bool{}
	total := map[string]int{}
	for _, stub := range stubs {
		if stub.OpenAPIGroupKey == nil || stub.OpenAPISourceKey == nil {
			continue
		}
		key, group := *stub.OpenAPISourceKey, *stub.OpenAPIGroupKey
		present[key] = true
		total[group]++
		if _, ok := owned[key]; !ok {
			targets[group] = append(targets[group], stub)
		}
	}
	candidates := map[string][]ownedStub{}
	var ids []int
	for _, row := range owned {
		if row.Group != "" && len(targets[row.Group]) > 0 && !present[row.Key] {
			candidates[row.Group] = append(candidates[row.Group], row)
			ids = append(ids, row.ID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryxContext(ctx, "SELECT id,type,response_body FROM reststubs WHERE id=ANY($1)", pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	fingerprints := map[int][32]byte{}
	for rows.Next() {
		var id int
		var body exampleBody
		if err := rows.Scan(&id, &body.Type, &body.Body); err != nil {
			return nil, err
		}
		fingerprints[id] = body.fingerprint()
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := map[string]ownedStub{}
	for group, old := range candidates {
		next := targets[group]
		if len(old) == 1 && total[group] == 1 {
			result[*next[0].OpenAPISourceKey] = old[0]
			continue
		}
		byBody := map[[32]byte][]ownedStub{}
		for _, row := range old {
			k := fingerprints[row.ID]
			byBody[k] = append(byBody[k], row)
		}
		newBodies := map[[32]byte][]string{}
		for _, stub := range next {
			k := (exampleBody{stub.Type, stub.ResponseBody}).fingerprint()
			newBodies[k] = append(newBodies[k], *stub.OpenAPISourceKey)
		}
		for k, keys := range newBodies {
			if len(keys) == 1 && len(byBody[k]) == 1 {
				result[keys[0]] = byBody[k][0]
			}
		}
	}
	return result, nil
}
