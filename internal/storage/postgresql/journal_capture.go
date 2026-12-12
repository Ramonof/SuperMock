package postgresql

import "context"

func (s *Storage) JournalBodyCapture(ctx context.Context, project int) (bool, error) {
	var enabled bool
	err := s.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM project_journal_capture WHERE project_id=$1)", project).Scan(&enabled)
	return enabled, err
}

func (s *Storage) SetJournalBodyCapture(ctx context.Context, project int, enabled bool) error {
	if enabled {
		_, err := s.db.ExecContext(ctx, "INSERT INTO project_journal_capture(project_id) VALUES ($1) ON CONFLICT DO NOTHING", project)
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM project_journal_capture WHERE project_id=$1", project)
	return err
}
