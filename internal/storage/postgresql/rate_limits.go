package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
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

func (s *Storage) beginRateLimitWrite(ctx context.Context, project int) (*sqlx.Tx, error) {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return nil, err
	}
	var id int
	if err := tx.QueryRowContext(ctx, "SELECT id FROM projects WHERE id=$1 FOR NO KEY UPDATE", project).Scan(&id); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

const updateRateLimitOnConflict = ` ON CONFLICT(project_id,name) DO UPDATE SET
	rate=EXCLUDED.rate, unit=EXCLUDED.unit, burst=EXCLUDED.burst, is_default=EXCLUDED.is_default,
	sampled_at=CASE WHEN (r.rate,r.unit,r.burst)=(EXCLUDED.rate,EXCLUDED.unit,EXCLUDED.burst) THEN r.sampled_at END`

func (s *Storage) ReplaceRateLimits(ctx context.Context, project int, settings models.RateLimits) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	tx, err := s.beginRateLimitWrite(ctx, project)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
			VALUES($1,$2,$3,$4,$5,$6)`+updateRateLimitOnConflict,
			project, name, limit.Rate, limit.Unit, limit.Burst, name == settings.Default)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Storage) RateLimit(ctx context.Context, project int, name string) (models.NamedRateLimit, error) {
	limit := models.NamedRateLimit{ID: name}
	err := s.db.QueryRowContext(ctx, "SELECT rate,unit,burst FROM rest_rate_limits WHERE project_id=$1 AND name=$2", project, name).Scan(&limit.Rate, &limit.Unit, &limit.Burst)
	return limit, err
}

func (s *Storage) CreateRateLimit(ctx context.Context, project int, limit models.NamedRateLimit) error {
	if err := limit.Validate(); err != nil {
		return err
	}
	return s.changeRateLimit(ctx, project, `INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst)
		VALUES($1,$2,$3,$4,$5)`, limit.ID, limit.Rate, limit.Unit, limit.Burst)
}

func (s *Storage) UpdateRateLimit(ctx context.Context, project int, limit models.NamedRateLimit) error {
	if err := limit.Validate(); err != nil {
		return err
	}
	return s.changeRateLimit(ctx, project, `UPDATE rest_rate_limits SET
		sampled_at=CASE WHEN (rate,unit,burst)=($3,$4,$5) THEN sampled_at END,
		rate=$3,unit=$4,burst=$5 WHERE project_id=$1 AND name=$2`, limit.ID, limit.Rate, limit.Unit, limit.Burst)
}

func (s *Storage) DeleteRateLimit(ctx context.Context, project int, name string) error {
	return s.changeRateLimit(ctx, project, "DELETE FROM rest_rate_limits WHERE project_id=$1 AND name=$2", name)
}

func (s *Storage) changeRateLimit(ctx context.Context, project int, statement string, args ...any) error {
	tx, err := s.beginRateLimitWrite(ctx, project)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, statement, append([]any{project}, args...)...)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return storage.ErrConflict
	}
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}
