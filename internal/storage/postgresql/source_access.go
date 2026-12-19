package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"SuperStub/internal/domain/models"
	"github.com/lib/pq"
)

// $1 and $2 are always the owner project and source name. Only the numeric
// directory ID from the authorized entry is embedded in this SQL fragment.
func sourceScopeClause(ctx context.Context, kind string) string {
	id, scoped := models.SourceScope(ctx)
	if !scoped {
		return ""
	}
	column := "csv_name"
	if kind == "database" {
		column = "database_name"
	}
	return " AND EXISTS (SELECT 1 FROM source_directory WHERE project_id=$1 AND " + column + "=$2 AND id=" + strconv.Itoa(id) + ")"
}

func (s *Storage) AccessibleSources(ctx context.Context, userID int, admin bool, id int) ([]models.SourceEntry, error) {
	entries, _, err := s.SourcePage(ctx, userID, admin, id, "", 0, 0)
	return entries, err
}

// Count and paginate the same authorized rows in a single snapshot. The left
// join still returns the total when the requested page is past the last one.
func (s *Storage) SourcePage(ctx context.Context, userID int, admin bool, id int, filter string, limit, offset int) ([]models.SourceEntry, int, error) {
	rows, err := s.db.QueryContext(ctx, `WITH visible AS (
        SELECT d.id,d.project_id,COALESCE(csv_name,database_name) AS name,
            CASE WHEN csv_name IS NULL THEN 'database' ELSE 'csv' END AS kind,
            CASE WHEN $2 THEN 'admin' ELSE r.role END AS role
        FROM source_directory d LEFT JOIN effective_source_roles r ON r.source_id=d.id AND r.user_id=$1
        WHERE ($2 OR r.user_id IS NOT NULL) AND ($3::int=0 OR d.id=$3)
            AND strpos(lower(COALESCE(csv_name,database_name)),lower($4))>0
    )
    SELECT n.total,COALESCE(p.id,0),COALESCE(p.project_id,0),COALESCE(p.name,''),COALESCE(p.kind,''),COALESCE(p.role,'')
    FROM (SELECT count(*) AS total FROM visible) n
    LEFT JOIN (SELECT * FROM visible ORDER BY project_id,name,kind,id LIMIT NULLIF($5::int,0) OFFSET $6) p ON true
    ORDER BY p.project_id,p.name,p.kind,p.id`, userID, admin, id, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	entries := []models.SourceEntry{}
	var total int
	for rows.Next() {
		var e models.SourceEntry
		if err := rows.Scan(&total, &e.ID, &e.ProjectID, &e.Name, &e.Kind, &e.Role); err != nil {
			return nil, 0, err
		}
		if e.ID != 0 {
			entries = append(entries, e)
		}
	}
	return entries, total, rows.Err()
}

// Return names and effective assignment targets only, without team membership or login details.
func (s *Storage) SourceSubjects(ctx context.Context, id int) ([]models.SourceSubject, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT 'user',u.id,u.username,COALESCE(r.role,'') FROM users u
		LEFT JOIN source_roles r ON r.user_id=u.id AND r.source_id=$1
		UNION ALL SELECT 'team',t.id,t.name,COALESCE(r.role,'') FROM teams t
		LEFT JOIN source_roles r ON r.team_id=t.id AND r.source_id=$1 ORDER BY 1,3`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []models.SourceSubject{}
	for rows.Next() {
		var subject models.SourceSubject
		if err := rows.Scan(&subject.Kind, &subject.ID, &subject.Name, &subject.Role); err != nil {
			return nil, err
		}
		list = append(list, subject)
	}
	return list, rows.Err()
}

func (s *Storage) SetSourceRole(ctx context.Context, source int, kind string, id int, role string) error {
	column := "user_id"
	if kind == "team" {
		column = "team_id"
	} else if kind != "user" {
		return sql.ErrNoRows
	}
	if role == "" {
		return s.db.QueryRowContext(ctx, "DELETE FROM source_roles WHERE source_id=$1 AND "+column+"=$2 RETURNING source_id", source, id).Scan(&source)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO source_roles(source_id,`+column+`,role) VALUES($1,$2,$3)
		ON CONFLICT(source_id,`+column+`) DO UPDATE SET role=excluded.role`, source, id, role)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}
