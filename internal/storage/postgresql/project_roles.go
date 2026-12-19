package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

func (s *Storage) ProjectRole(ctx context.Context, user, project int) (string, error) {
	var role string
	err := s.db.GetContext(ctx, &role, `SELECT role FROM effective_project_roles WHERE user_id=$1 AND project_id=$2`, user, project)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

// Only project administrators need the names of potential recipients.
// A workspace grant is represented by ID zero, never by a real user or team.
func (s *Storage) ProjectSubjects(ctx context.Context, project int, candidates bool) ([]models.ProjectSubject, error) {
	var exists bool
	if err := s.db.GetContext(ctx, &exists, "SELECT EXISTS(SELECT 1 FROM projects WHERE id=$1)", project); err != nil {
		return nil, err
	}
	if !exists {
		return nil, sql.ErrNoRows
	}
	list := []models.ProjectSubject{}
	err := s.db.SelectContext(ctx, &list, `SELECT kind,id,name,COALESCE(role,'') AS role FROM (
		SELECT 'workspace' AS kind, 0 AS id, 'Everyone in this workspace' AS name,
			(SELECT role FROM project_workspace_roles WHERE project_id=$1) AS role
		UNION ALL
		SELECT 'team',t.id,t.name,r.role FROM teams t LEFT JOIN project_team_roles r ON r.team_id=t.id AND r.project_id=$1
		UNION ALL
		SELECT 'user',u.id,u.username,r.role FROM users u LEFT JOIN role_models r ON r.user_id=u.id AND r.project_id=$1
			WHERE u.role='user'
	) recipients WHERE $2::boolean OR role IS NOT NULL ORDER BY kind DESC,name,id`, project, candidates)
	return list, err
}

func (s *Storage) SetProjectRole(ctx context.Context, project int, kind string, id int, role string) error {
	var upsert, remove string
	args := []any{project, id}
	switch kind {
	case "user":
		upsert = `INSERT INTO role_models(project_id,user_id,role)
			SELECT $1,id,$3 FROM users WHERE id=$2 AND role='user'
			ON CONFLICT(project_id,user_id) DO UPDATE SET role=excluded.role`
		remove = "DELETE FROM role_models WHERE project_id=$1 AND user_id=$2"
	case "team":
		upsert = `INSERT INTO project_team_roles(project_id,team_id,role) VALUES($1,$2,$3)
			ON CONFLICT(project_id,team_id) DO UPDATE SET role=excluded.role`
		remove = "DELETE FROM project_team_roles WHERE project_id=$1 AND team_id=$2"
	case "workspace":
		if id != 0 {
			return sql.ErrNoRows
		}
		args = args[:1]
		upsert = `INSERT INTO project_workspace_roles(project_id,role) VALUES($1,$2)
			ON CONFLICT(project_id) DO UPDATE SET role=excluded.role`
		remove = "DELETE FROM project_workspace_roles WHERE project_id=$1"
	default:
		return sql.ErrNoRows
	}
	query := remove
	if role != "" {
		query = upsert
		args = append(args, role)
	}
	result, err := s.execAuditedChange(ctx, query, args...)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if n == 0 && err == nil {
		return sql.ErrNoRows
	}
	return err
}
