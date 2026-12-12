package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) JournalSettings(ctx context.Context, project int) (models.JournalSettings, error) {
	var settings models.JournalSettings
	err := s.db.QueryRowContext(ctx, "SELECT record_bodies,header_names,query_names,cookie_names,record_url,record_origin FROM project_journal_capture WHERE project_id=$1", project).
		Scan(&settings.RecordBodies, pq.Array(&settings.HeaderNames), pq.Array(&settings.QueryNames), pq.Array(&settings.CookieNames), &settings.RecordURL, &settings.RecordOrigin)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return settings, err
}

func (s *Storage) UpdateJournalSettings(ctx context.Context, project int, u models.JournalSettingsUpdate) (models.JournalSettings, error) {
	var settings models.JournalSettings
	if err := u.Validate(); err != nil {
		return settings, err
	}
	err := s.db.QueryRowContext(ctx, `INSERT INTO project_journal_capture(project_id,record_bodies,header_names,query_names,cookie_names,record_url,record_origin)
		VALUES($1,COALESCE($2,false),COALESCE($3::text[],'{}'),COALESCE($4::text[],'{}'),COALESCE($5::text[],'{}'),COALESCE($6,false),COALESCE($7,false))
		ON CONFLICT(project_id) DO UPDATE SET
			record_bodies=COALESCE($2,project_journal_capture.record_bodies),
			header_names=COALESCE($3,project_journal_capture.header_names),
			query_names=COALESCE($4,project_journal_capture.query_names),
			cookie_names=COALESCE($5,project_journal_capture.cookie_names),
			record_url=COALESCE($6,project_journal_capture.record_url),
			record_origin=COALESCE($7,project_journal_capture.record_origin)
		RETURNING record_bodies,header_names,query_names,cookie_names,record_url,record_origin`, project, u.RecordBodies, pq.Array(u.HeaderNames), pq.Array(u.QueryNames), pq.Array(u.CookieNames), u.RecordURL, u.RecordOrigin).
		Scan(&settings.RecordBodies, pq.Array(&settings.HeaderNames), pq.Array(&settings.QueryNames), pq.Array(&settings.CookieNames), &settings.RecordURL, &settings.RecordOrigin)
	return settings, err
}
