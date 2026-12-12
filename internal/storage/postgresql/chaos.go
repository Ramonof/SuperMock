package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"SuperStub/internal/domain/models"
)

func (s *Storage) ChaosSettings(ctx context.Context, project int) (models.ChaosSettings, error) {
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT settings FROM project_chaos WHERE project_id=$1", project).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return models.DefaultChaosSettings(), nil
	}
	var settings models.ChaosSettings
	if err == nil {
		err = json.Unmarshal(raw, &settings)
	}
	if err == nil {
		err = settings.Validate()
	}
	return settings, err
}

func (s *Storage) PutChaosSettings(ctx context.Context, project int, settings models.ChaosSettings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.execAuditedChange(ctx, `INSERT INTO project_chaos(project_id,settings) VALUES($1,$2)
		ON CONFLICT(project_id) DO UPDATE SET settings=EXCLUDED.settings`, project, string(raw))
	return err
}
