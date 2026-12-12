package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
)

func (s *Storage) ProjectDelay(ctx context.Context, project int) (models.DelayDistribution, error) {
	var delay models.DelayDistribution
	err := s.db.QueryRowContext(ctx, "SELECT distribution FROM project_response_delays WHERE project_id=$1", project).Scan(&delay)
	if errors.Is(err, sql.ErrNoRows) {
		return models.DelayDistribution{Type: "none"}, nil
	}
	return delay, err
}

func (s *Storage) PutProjectDelay(ctx context.Context, project int, delay models.DelayDistribution) error {
	if err := delay.Validate(); err != nil {
		return err
	}
	if delay.Type == "none" {
		_, err := s.execAuditedChange(ctx, "DELETE FROM project_response_delays WHERE project_id=$1", project)
		return err
	}
	_, err := s.execAuditedChange(ctx, `INSERT INTO project_response_delays(project_id,distribution) VALUES($1,$2)
		ON CONFLICT(project_id) DO UPDATE SET distribution=EXCLUDED.distribution`, project, delay)
	return err
}
