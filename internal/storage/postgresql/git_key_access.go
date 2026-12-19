package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func (s *Storage) CanUseGitKey(ctx context.Context, key string, user int) (bool, error) {
	var allowed bool
	err := s.db.GetContext(ctx, &allowed, `SELECT EXISTS(SELECT 1 FROM effective_git_key_access WHERE key_id=$1 AND user_id=$2)`, key, user)
	return allowed, err
}

func (s *Storage) GitKeySubjects(ctx context.Context, key string) ([]models.SourceSubject, error) {
	var exists bool
	if err := s.db.GetContext(ctx, &exists, "SELECT true FROM git_ssh_keys WHERE id=$1", key); err != nil {
		return nil, err
	}
	list := []models.SourceSubject{}
	err := s.db.SelectContext(ctx, &list, `SELECT 'user' AS kind,u.id,u.username AS name,CASE WHEN a.key_id IS NULL THEN '' ELSE 'use' END AS role
        FROM users u LEFT JOIN git_key_access a ON a.user_id=u.id AND a.key_id=$1 WHERE u.role!='admin'
        UNION ALL SELECT 'team',t.id,t.name,CASE WHEN a.key_id IS NULL THEN '' ELSE 'use' END
        FROM teams t LEFT JOIN git_key_access a ON a.team_id=t.id AND a.key_id=$1 ORDER BY 1,3`, key)
	return list, err
}

func (s *Storage) SetGitKeyAccess(ctx context.Context, key, kind string, id int, grant bool) error {
	var column string
	switch kind {
	case "user":
		column = "user_id"
	case "team":
		column = "team_id"
	default:
		return sql.ErrNoRows
	}
	query := "DELETE FROM git_key_access WHERE key_id=$1 AND " + column + "=$2"
	if grant {
		query = "INSERT INTO git_key_access(key_id," + column + ") VALUES ($1,$2) ON CONFLICT DO NOTHING"
	}
	_, err := s.execAuditedChange(ctx, query, key, id)
	if errors.Is(gitKeyError(err), storage.ErrConflict) {
		return sql.ErrNoRows
	}
	return err
}
