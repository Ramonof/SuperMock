package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
)

func (s *Storage) TeamPage(ctx context.Context, filter string, limit, offset int) ([]models.TeamSummary, int, error) {
	rows, err := s.db.QueryContext(ctx, `WITH matches AS (
        SELECT id,name FROM teams WHERE strpos(lower(name),lower($1))>0
    )
    SELECT counts.total,COALESCE(t.id,0),COALESCE(t.name,'')
    FROM (SELECT count(*) AS total FROM matches) counts
    LEFT JOIN (SELECT * FROM matches ORDER BY lower(name),id LIMIT $2 OFFSET $3) t ON true
    ORDER BY lower(t.name),t.id`, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	teams := []models.TeamSummary{}
	var total int
	for rows.Next() {
		var team models.TeamSummary
		if err := rows.Scan(&total, &team.ID, &team.Name); err != nil {
			return nil, 0, err
		}
		if team.ID != 0 {
			teams = append(teams, team)
		}
	}
	return teams, total, rows.Err()
}

func (s *Storage) TeamByID(ctx context.Context, id int) (models.TeamSummary, error) {
	var team models.TeamSummary
	err := s.db.GetContext(ctx, &team, "SELECT id,name FROM teams WHERE id=$1", id)
	return team, err
}

func (s *Storage) TeamRoster(ctx context.Context, id int) ([]models.TeamRosterEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT u.id,u.username,m.role FROM teams t
        LEFT JOIN team_members m ON m.team_id=t.id
        LEFT JOIN users u ON m.user_id=u.id
        WHERE t.id=$1 ORDER BY lower(u.username),u.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found bool
	members := []models.TeamRosterEntry{}
	for rows.Next() {
		found = true
		var user sql.NullInt64
		var name, role sql.NullString
		if err := rows.Scan(&user, &name, &role); err != nil {
			return nil, err
		}
		if user.Valid {
			members = append(members, models.TeamRosterEntry{ID: int(user.Int64), Username: name.String, Permission: "team_" + role.String})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !found {
		return nil, sql.ErrNoRows
	}
	return members, nil
}
