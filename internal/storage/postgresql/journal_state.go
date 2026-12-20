package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
	"database/sql"
	"errors"
	"github.com/lib/pq"
)

// Read the context expression and only the requested keys from a single
// snapshot. Release the connection before opening a journal cursor.
func (s *Storage) JournalStateSnapshot(ctx context.Context, project int, keys []string) (string, map[models.StateAddress]string, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return "", nil, err
	}
	defer tx.Rollback()
	var expression string
	err = tx.GetContext(ctx, &expression, "SELECT default_context_expression FROM project_state_settings WHERE project_id=$1", project)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT context_name,state_key,value FROM dynamic_state_values WHERE project_id=$1 AND state_key=ANY($2) LIMIT 10001`, project, pq.Array(keys))
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	values := make(map[models.StateAddress]string)
	remaining := 16 << 20
	for rows.Next() {
		var addr models.StateAddress
		var value string
		if err := rows.Scan(&addr.Context, &addr.Key, &value); err != nil {
			return "", nil, err
		}
		remaining -= len(addr.Context) + len(addr.Key) + len(value)
		if remaining < 0 || len(values) >= 10000 {
			return "", nil, errors.New("journal state snapshot exceeds limits")
		}
		values[addr] = value
	}
	if err := rows.Err(); err != nil {
		return "", nil, err
	}
	return expression, values, tx.Commit()
}
