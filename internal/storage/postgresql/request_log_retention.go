package postgresql

import (
	"context"
	"errors"
	"github.com/lib/pq"
)

// Use the installation pool so a daily sweep doesn't open a pool per account.
func (s *Storage) PruneRestRequestLogs(ctx context.Context, days int) (int64, error) {
	if days < 1 || days > 3650 {
		return 0, errors.New("request log retention must be between 1 and 3650 days")
	}
	var schemas []string
	if s.directory != nil {
		if err := s.db.SelectContext(ctx, &schemas, `SELECT personal_schema FROM workspace_accounts WHERE personal_schema IS NOT NULL`); err != nil {
			return 0, err
		}
		for _, schema := range schemas {
			if !personalSchema.MatchString(schema) {
				return 0, errors.New("invalid personal workspace schema")
			}
		}
	}
	var deleted int64
	for _, schema := range append([]string{""}, schemas...) {
		table := "rest_request_logs"
		if schema != "" {
			table = pq.QuoteIdentifier(schema) + "." + table
		}
		result, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE created_at < now() - ($1 * interval '1 day')`, days)
		if err != nil {
			return deleted, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return deleted, err
		}
		deleted += n
	}
	return deleted, nil
}
