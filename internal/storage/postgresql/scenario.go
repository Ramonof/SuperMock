package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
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
	err = tx.SelectContext(ctx, &locked, `SELECT name,state FROM rest_scenarios WHERE project_id=$1 AND name=ANY($2)
		ORDER BY name FOR UPDATE`, project, pq.Array(names))
	if err != nil {
		return models.RestStub{}, false, err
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
