package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func (s *Storage) UserTeams(ctx context.Context, user int, filter string) ([]models.TeamSummary, error) {
	teams := []models.TeamSummary{}
	err := s.db.SelectContext(ctx, &teams, `SELECT t.id,t.name FROM teams t
		JOIN team_members m ON m.team_id=t.id
		WHERE m.user_id=$1 AND strpos(lower(t.name),lower($2))>0
		ORDER BY lower(t.name),t.id`, user, filter)
	return teams, err
}

func (s *Storage) TeamDirectory(ctx context.Context) (models.TeamDirectory, error) {
	d := models.TeamDirectory{Teams: []models.Team{}, Users: []models.DirectoryUser{}}
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return d, err
	}
	defer tx.Rollback()
	if err = tx.SelectContext(ctx, &d.Users, "SELECT id,username FROM users ORDER BY username"); err != nil {
		return d, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT t.id,t.name,m.user_id FROM teams t LEFT JOIN team_members m ON m.team_id=t.id ORDER BY t.name,t.id,m.user_id`)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int
		var name string
		var user sql.NullInt64
		if err := rows.Scan(&id, &name, &user); err != nil {
			return d, err
		}
		if len(d.Teams) == 0 || d.Teams[len(d.Teams)-1].ID != id {
			d.Teams = append(d.Teams, models.Team{ID: id, Name: name, Members: []int{}})
		}
		if user.Valid {
			team := &d.Teams[len(d.Teams)-1]
			team.Members = append(team.Members, int(user.Int64))
		}
	}
	if err := rows.Err(); err != nil {
		return d, err
	}
	return d, tx.Commit()
}

func (s *Storage) SaveTeam(ctx context.Context, id int, name string) (models.Team, error) {
	team := models.Team{Name: name, Members: []int{}}
	query, args := "INSERT INTO teams(name) VALUES($1) RETURNING id", []any{name}
	if id != 0 {
		query, args = "UPDATE teams SET name=$1 WHERE id=$2 RETURNING id", []any{name, id}
	}
	err := s.db.QueryRowContext(ctx, query, args...).Scan(&team.ID)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return team, storage.ErrConflict
	}
	return team, err
}

func (s *Storage) DeleteTeam(ctx context.Context, id int) error {
	return s.db.QueryRowContext(ctx, "DELETE FROM teams WHERE id=$1 RETURNING id", id).Scan(&id)
}

func (s *Storage) SetTeamMember(ctx context.Context, team, user int, add bool) error {
	if !add {
		return s.db.QueryRowContext(ctx, "DELETE FROM team_members WHERE team_id=$1 AND user_id=$2 RETURNING user_id", team, user).Scan(&user)
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO team_members(team_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", team, user)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}
