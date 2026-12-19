package postgresql

import (
	"context"
	"encoding/json"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func templateCatalogue(ctx context.Context, db sqlx.QueryerContext) (models.TemplateCatalogue, error) {
	rows, err := db.QueryContext(ctx, `SELECT summary FROM api_templates ORDER BY slug COLLATE "C"`)
	if err != nil {
		return models.TemplateCatalogue{}, err
	}
	defer rows.Close()
	summaries := []models.TemplateSummary{}
	for rows.Next() {
		var raw []byte
		var item models.TemplateSummary
		if err := rows.Scan(&raw); err != nil {
			return models.TemplateCatalogue{}, err
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return models.TemplateCatalogue{}, err
		}
		summaries = append(summaries, item)
	}
	return models.CatalogueSnapshot(summaries), rows.Err()
}

func (s *Storage) ListAPITemplates(ctx context.Context) (models.TemplateCatalogue, error) {
	return templateCatalogue(ctx, s.db)
}

func (s *Storage) APITemplate(ctx context.Context, slug string) (models.APITemplate, error) {
	var raw []byte
	var item models.APITemplate
	if err := s.db.GetContext(ctx, &raw, "SELECT definition FROM api_templates WHERE slug=$1", slug); err != nil {
		return item, err
	}
	err := json.Unmarshal(raw, &item)
	return item, err
}

func (s *Storage) UpdateAPITemplates(ctx context.Context, expected string, changes []models.APITemplate, remove []string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize catalogue writers, including the first insert into an empty
	// workspace. Readers still see the last fully committed catalogue.
	if _, err = tx.ExecContext(ctx, "LOCK TABLE api_templates IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return err
	}
	current, err := templateCatalogue(ctx, tx)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return storage.ErrConflict
	}
	if len(remove) > 0 {
		if _, err = tx.ExecContext(ctx, "DELETE FROM api_templates WHERE slug=ANY($1)", pq.Array(remove)); err != nil {
			return err
		}
	}
	for _, item := range changes {
		body, summary, err := item.Encode()
		if err != nil {
			return err
		}
		info, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO api_templates(slug,summary,definition,updated_by)
    VALUES($1,$2,$3,$4)
    ON CONFLICT(slug) DO UPDATE SET summary=excluded.summary,definition=excluded.definition,
    updated_by=excluded.updated_by,updated_at=now()`, item.Slug, string(info), body, audit.Actor(ctx)); err != nil {
			return err
		}
	}
	return tx.Commit()
}
