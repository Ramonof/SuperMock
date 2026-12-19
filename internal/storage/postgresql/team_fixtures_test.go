package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

// Seed older schema versions in project, source and audit regression tests.
func (s *Storage) SaveTeam(ctx context.Context, id int, name string) (models.Team, error) {
	team := models.Team{Name: name, Members: []int{}}
	query, args := "INSERT INTO teams(name) VALUES($1) RETURNING id", []any{name}
	if id != 0 {
		query, args = "UPDATE teams SET name=$1 WHERE id=$2 RETURNING id", []any{name, id}
	}
	err := s.scanAuditedChange(ctx, query, args, &team.ID)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return team, storage.ErrConflict
	}
	return team, err
}

func (s *Storage) DeleteTeam(ctx context.Context, id int) error {
	return s.getAuditedChange(ctx, &id, "DELETE FROM teams WHERE id=$1 RETURNING id", id)
}

func (s *Storage) SetTeamMember(ctx context.Context, team, user int, add bool) error {
	if !add {
		return s.getAuditedChange(ctx, &user, "DELETE FROM team_members WHERE team_id=$1 AND user_id=$2 RETURNING user_id", team, user)
	}
	_, err := s.execAuditedChange(ctx, "INSERT INTO team_members(team_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", team, user)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return sql.ErrNoRows
	}
	return err
}
