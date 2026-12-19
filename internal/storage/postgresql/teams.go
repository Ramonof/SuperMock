package postgresql

import (
	"context"
	"database/sql"

	"SuperStub/internal/domain/models"
)

func (s *Storage) UserTeams(ctx context.Context, user int, filter string) ([]models.TeamSummary, error) {
	teams := []models.TeamSummary{}
	err := s.db.SelectContext(ctx, &teams, `SELECT t.id,t.name FROM teams t
		JOIN team_members m ON m.team_id=t.id
		WHERE m.user_id=$1 AND strpos(lower(t.name),lower($2))>0
		ORDER BY lower(t.name),t.id`, user, filter)
	return teams, err
}

func (s *Storage) TeamDirectory(ctx context.Context, actor int, admin bool) (models.TeamDirectory, error) {
	d := models.TeamDirectory{Teams: []models.Team{}, Users: []models.DirectoryUser{}}
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	if err = tx.SelectContext(ctx, &d.Users, "SELECT id,username FROM users ORDER BY username"); err != nil {
		return d, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.name,m.user_id,COALESCE(m.role,'') FROM teams t LEFT JOIN team_members m ON m.team_id=t.id ORDER BY t.name,t.id,m.user_id`)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name, role string
		var user sql.NullInt64
		if err := rows.Scan(&id, &name, &user, &role); err != nil {
			return d, err
		}
		if len(d.Teams) == 0 || d.Teams[len(d.Teams)-1].ID != id {
			d.Teams = append(d.Teams, models.Team{ID: id, Name: name, Members: []int{}, Administrators: []int{}, CanManage: admin})
		}
		if user.Valid {
			team := &d.Teams[len(d.Teams)-1]
			id := int(user.Int64)
			team.Members = append(team.Members, id)
			if role == "admin" {
				team.Administrators = append(team.Administrators, id)
				team.CanManage = team.CanManage || actor == id
			}
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	return d, tx.Commit()
}
