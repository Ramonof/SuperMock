package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Select and advance under the same row locks, including sequence counters.
// Named scenarios shared by several routes or service instances thus have
// one ordered history. Unrelated scenarios can advance independently.
func (s *Storage) SelectRestScenario(ctx context.Context, project int, candidates []models.RestStub, bodyChecked bool) (models.RestStub, bool, error) {
	var names []string
	for _, stub := range candidates {
		if rule := stub.ScenarioRule(); rule != nil {
			names = append(names, rule.Name)
		}
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return models.RestStub{}, false, err
	}
	defer tx.Rollback()
	var locked []struct{ Name, State string }
	if len(names) > 0 {
		err = tx.SelectContext(ctx, &locked, `SELECT name,state FROM rest_scenarios WHERE project_id=$1 AND name=ANY($2)
			ORDER BY name FOR UPDATE`, project, pq.Array(names))
		if err != nil {
			return models.RestStub{}, false, err
		}
	}
	states := make(map[string]string, len(locked))
	for _, row := range locked {
		states[row.Name] = row.State
	}
	for _, stub := range candidates {
		rule := stub.ScenarioRule()
		if rule != nil {
			current, exists := states[rule.Name]
			if !exists || (rule.Required != "" && rule.Required != current) {
				continue
			}
		}
		if !bodyChecked && stub.HasBodyPatterns() {
			return stub, true, nil
		}
		if stub.EffectiveRateLimit != "" || stub.RateLimitName != nil {
			var retry int
			if err := tx.QueryRowContext(ctx, "SELECT take_rest_rate_limit($1,$2)", project, stub.RateLimitName).Scan(&retry); err != nil {
				return stub, false, err
			}
			if retry > 0 {
				return stub, true, &models.RateLimitExceeded{RetryAfter: retry}
			}
		}
		if rule != nil && rule.Next != "" && rule.Next != states[rule.Name] {
			if _, err := tx.ExecContext(ctx, "UPDATE rest_scenarios SET state=$3 WHERE project_id=$1 AND name=$2", project, rule.Name, rule.Next); err != nil {
				return stub, false, err
			}
		}
		if stub.ResponseSequence != "" && stub.ResponseSequence != "[]" {
			stub, err = nextRestResponse(ctx, tx, stub)
			if err != nil {
				return stub, false, err
			}
		}
		return stub, true, tx.Commit()
	}
	return models.RestStub{}, false, nil
}

func (s *Storage) ListRestScenarios(ctx context.Context, project int) ([]models.ScenarioState, error) {
	return listRestScenarios(ctx, s.db, project)
}

func listRestScenarios(ctx context.Context, q sqlx.QueryerContext, project int) ([]models.ScenarioState, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.name, s.state, array_agg(DISTINCT v.value ORDER BY v.value)
		FROM rest_scenarios s JOIN reststubs r ON r.project_id=s.project_id AND r.request_conditions #>> '{scenario,name}'=s.name
		CROSS JOIN LATERAL (VALUES ('Started'),(r.request_conditions #>> '{scenario,requiredState}'),(r.request_conditions #>> '{scenario,newState}')) v(value)
		WHERE s.project_id=$1 AND v.value IS NOT NULL AND v.value <> '' GROUP BY s.name, s.state ORDER BY s.name`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []models.ScenarioState{}
	for rows.Next() {
		var item models.ScenarioState
		if err := rows.Scan(&item.Name, &item.State, pq.Array(&item.PossibleStates)); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Storage) SetRestScenario(ctx context.Context, project int, name, state string) error {
	var exists, updated bool
	err := s.db.QueryRowContext(ctx, `WITH target AS MATERIALIZED (
		SELECT name FROM rest_scenarios WHERE project_id=$1 AND name=$2 FOR UPDATE
	), changed AS (
		UPDATE rest_scenarios s SET state=$3 FROM target
		WHERE s.project_id=$1 AND s.name=target.name AND ($3='Started' OR EXISTS (
			SELECT 1 FROM reststubs r WHERE r.project_id=$1 AND r.request_conditions #>> '{scenario,name}'=$2
			AND $3 IN (r.request_conditions #>> '{scenario,requiredState}', r.request_conditions #>> '{scenario,newState}')
		)) RETURNING 1
	) SELECT EXISTS(SELECT 1 FROM target), EXISTS(SELECT 1 FROM changed)`, project, name, state).Scan(&exists, &updated)
	switch {
	case err != nil:
		return err
	case !exists:
		return sql.ErrNoRows
	case !updated:
		return models.ErrUnknownScenarioState
	default:
		return nil
	}
}

const resetRestScenarios = `WITH locked AS MATERIALIZED (
		SELECT name FROM rest_scenarios WHERE project_id=$1 ORDER BY name FOR UPDATE
	) UPDATE rest_scenarios s SET state='Started' FROM locked WHERE s.project_id=$1 AND s.name=locked.name`

func (s *Storage) ResetRestScenarios(ctx context.Context, project int) error {
	_, err := s.db.ExecContext(ctx, resetRestScenarios, project)
	return err
}

// Keep current states, possible transitions and the corresponding mappings
// on one snapshot. The summary path never loads stub bodies.
func (s *Storage) WireScenarios(ctx context.Context, project int, summary bool) ([]models.ScenarioState, []models.RestStub, error) {
	if summary {
		var states []models.ScenarioState
		err := s.db.SelectContext(ctx, &states, "SELECT name,state FROM rest_scenarios WHERE project_id=$1 ORDER BY name", project)
		return states, nil, err
	}
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	states, err := listRestScenarios(ctx, tx, project)
	if err != nil {
		return nil, nil, err
	}
	var stubs []models.RestStub
	if len(states) > 0 {
		if err = tx.SelectContext(ctx, &stubs, `SELECT * FROM reststubs WHERE project_id=$1 AND request_conditions #>> '{scenario,name}' IS NOT NULL ORDER BY id`, project); err != nil {
			return nil, nil, err
		}
	}
	return states, stubs, tx.Commit()
}
