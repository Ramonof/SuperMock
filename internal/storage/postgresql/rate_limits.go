package postgresql

import (
	"context"
	"errors"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func rateLimitForeignKeyError(err error) bool {
	var pg *pq.Error
	return errors.As(err, &pg) && pg.Code == "23503" && pg.Constraint == "reststubs_rate_limit_fk"
}

func (s *Storage) RateLimits(ctx context.Context, project int) (models.RateLimits, error) {
	result := models.RateLimits{Limits: map[string]models.RateLimit{}}
	rows, err := s.db.QueryContext(ctx, "SELECT name,rate,unit,burst,is_default FROM rest_rate_limits WHERE project_id=$1", project)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var limit models.RateLimit
		var isDefault bool
		if err := rows.Scan(&name, &limit.Rate, &limit.Unit, &limit.Burst, &isDefault); err != nil {
			return result, err
		}
		result.Limits[name] = limit
		if isDefault {
			result.Default = name
		}
	}
	return result, rows.Err()
}

func (s *Storage) ReplaceRateLimits(ctx context.Context, project int, settings models.RateLimits) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int
	if err := tx.QueryRowContext(ctx, "SELECT id FROM projects WHERE id=$1 FOR NO KEY UPDATE", project).Scan(&id); err != nil {
		return err
	}
	names := make([]string, 0, len(settings.Limits))
	for name := range settings.Limits {
		names = append(names, name)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM rest_rate_limits WHERE project_id=$1 AND NOT(name=ANY($2))", project, pq.Array(names)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE rest_rate_limits SET is_default=false WHERE project_id=$1 AND is_default AND name<>$2", project, settings.Default); err != nil {
		return err
	}
	for name, limit := range settings.Limits {
		_, err := tx.ExecContext(ctx, `INSERT INTO rest_rate_limits AS r(project_id,name,rate,unit,burst,is_default)
			VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(project_id,name) DO UPDATE SET
			rate=EXCLUDED.rate, unit=EXCLUDED.unit, burst=EXCLUDED.burst, is_default=EXCLUDED.is_default,
			sampled_at=CASE WHEN (r.rate,r.unit,r.burst)=(EXCLUDED.rate,EXCLUDED.unit,EXCLUDED.burst) THEN r.sampled_at END`,
			project, name, limit.Rate, limit.Unit, limit.Burst, name == settings.Default)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
