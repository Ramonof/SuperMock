package postgresql

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"context"
	"database/sql"
	"errors"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

func teamWriteError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) {
		switch pg.Code {
		case "23505":
			return storage.ErrConflict
		case "23503":
			return sql.ErrNoRows
		}
	}
	return err
}

func (s *Storage) CreateManagedTeam(ctx context.Context, actor int, name string) (models.Team, error) {
	team := models.Team{Name: name, Members: []int{actor}, Administrators: []int{actor}, CanManage: true}
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return team, err
	}
	defer tx.Rollback()
	if err := tx.GetContext(ctx, &team.ID, `INSERT INTO teams(name) VALUES($1) RETURNING id`, name); err != nil {
		return team, teamWriteError(err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO team_members(team_id,user_id,role) VALUES($1,$2,'admin')`, team.ID, actor); err != nil {
		return team, teamWriteError(err)
	}
	return team, tx.Commit()
}

// Team membership changes and authorization share one transaction and a
// team row lock. A queued write sees a revocation that committed before it.
func (s *Storage) withTeamAdmin(ctx context.Context, actor, id int, change func(*sqlx.Tx) error) error {
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var workspaceRole string
	if err = tx.GetContext(ctx, &workspaceRole, "SELECT role FROM users WHERE id=$1 FOR SHARE", actor); err != nil {
		return err
	}
	var locked int
	if err = tx.GetContext(ctx, &locked, "SELECT id FROM teams WHERE id=$1 FOR UPDATE", id); err != nil {
		return err
	}
	if workspaceRole != "admin" {
		var allowed bool
		if err = tx.GetContext(ctx, &allowed, `SELECT EXISTS(SELECT 1 FROM team_members WHERE team_id=$1 AND user_id=$2 AND role='admin')`, id, actor); err != nil {
			return err
		}
		if !allowed {
			return storage.ErrNotTeamAdmin
		}
	}
	if err = change(tx); err != nil {
		return teamWriteError(err)
	}
	return tx.Commit()
}

func (s *Storage) RenameManagedTeam(ctx context.Context, actor, id int, name string) error {
	return s.withTeamAdmin(ctx, actor, id, func(tx *sqlx.Tx) error {
		_, err := tx.ExecContext(ctx, "UPDATE teams SET name=$2 WHERE id=$1 AND name<>$2", id, name)
		return err
	})
}

func (s *Storage) DeleteManagedTeam(ctx context.Context, actor, id int) error {
	return s.withTeamAdmin(ctx, actor, id, func(tx *sqlx.Tx) error {
		// Snapshot names in the audit log before the team disappears.
		if _, err := tx.ExecContext(ctx, "DELETE FROM team_members WHERE team_id=$1", id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM teams WHERE id=$1", id)
		return err
	})
}

func (s *Storage) ChangeTeamMember(ctx context.Context, actor, id, user int, action string) error {
	return s.withTeamAdmin(ctx, actor, id, func(tx *sqlx.Tx) error {
		var err error
		switch action {
		case "remove":
			err = tx.GetContext(ctx, &user, "DELETE FROM team_members WHERE team_id=$1 AND user_id=$2 RETURNING user_id", id, user)
		case "add":
			// Legacy PUT establishes membership, never demotes an existing admin.
			_, err = tx.ExecContext(ctx, "INSERT INTO team_members(team_id,user_id) VALUES($1,$2) ON CONFLICT DO NOTHING", id, user)
		case "admin", "member":
			_, err = tx.ExecContext(ctx, `INSERT INTO team_members(team_id,user_id,role) VALUES($1,$2,$3)
                ON CONFLICT(team_id,user_id) DO UPDATE SET role=excluded.role WHERE team_members.role<>excluded.role`, id, user, action)
		default:
			return errors.New("invalid team action")
		}
		return err
	})
}
