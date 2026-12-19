package postgresql

import (
	"context"
	"database/sql"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

// Build the ordering only from known columns. A stable ID tie-breaker keeps
// pagination deterministic even for projects created at the same instant.
func projectOrdering(sort string) (string, error) {
	if sort == "" {
		sort = "-createdDate"
	}
	fields := strings.Split(sort, ",")
	if len(fields) > 2 {
		return "", storage.ErrProjectSort
	}
	var order []string
	seen := map[string]bool{}
	for _, field := range fields {
		name := strings.TrimPrefix(field, "-")
		column := map[string]string{"name": "lower(p.name)", "createdDate": "p.created_at"}[name]
		if column == "" || seen[name] {
			return "", storage.ErrProjectSort
		}
		seen[name] = true
		if strings.HasPrefix(field, "-") {
			column += " DESC"
		}
		order = append(order, column)
	}
	return strings.Join(order, ",") + ",p.id", nil
}

func (s *Storage) UserProjects(ctx context.Context, user int, filter models.UserProjectFilter) ([]models.AccessibleProject, int, error) {
	order, err := projectOrdering(filter.Sort)
	if err != nil {
		return nil, 0, err
	}
	// Evaluate the target account's visibility before applying the optional
	// direct-grant filter, even when the caller is a workspace administrator.
	rows, err := s.db.QueryContext(ctx, `WITH visible AS (
		SELECT p.id,p.name,p.created_at,CASE WHEN u.role='admin' THEN 'admin' ELSE r.role END AS role,
		       row_number() OVER (ORDER BY `+order+`) AS pos
		FROM projects p JOIN users u ON u.id=$1
		LEFT JOIN effective_project_roles r ON r.project_id=p.id AND r.user_id=u.id
		WHERE (u.role='admin' OR r.role IS NOT NULL) AND strpos(lower(p.name),lower($2))>0
		AND ($3::text='' OR
			($3='team' AND EXISTS(SELECT 1 FROM project_team_roles WHERE project_id=p.id AND team_id=$4)) OR
			($3='user' AND EXISTS(SELECT 1 FROM role_models WHERE project_id=p.id AND user_id=$4)))
	)
	SELECT n.total,p.id,p.name,p.created_at,p.role
	FROM (SELECT count(*) AS total FROM visible) n
	LEFT JOIN (SELECT * FROM visible ORDER BY pos LIMIT $5 OFFSET $6) p ON true
	ORDER BY p.pos`, user, filter.Name, filter.SubjectType, filter.SubjectID, filter.Limit, filter.Offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	entries := []models.AccessibleProject{}
	var total int
	for rows.Next() {
		var id sql.NullInt64
		var name, role sql.NullString
		var created sql.NullTime
		if err := rows.Scan(&total, &id, &name, &created, &role); err != nil {
			return nil, 0, err
		}
		if id.Valid {
			entries = append(entries, models.AccessibleProject{ID: int(id.Int64), Name: name.String, CreatedDate: created.Time, Role: role.String})
		}
	}
	return entries, total, rows.Err()
}
