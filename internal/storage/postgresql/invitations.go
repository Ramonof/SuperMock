package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
	"golang.org/x/crypto/bcrypt"
)

const invitationColumns = `id,sender_id,recipient,role,created,expires_at,true AS new_user,
    COALESCE(team_id,0) AS team_id,team_role,COALESCE(project_id,0) AS project_id,project_role`

func (s *Storage) InviteMember(ctx context.Context, sender int, address, role string, access models.InvitationAccess, digest [32]byte) (models.Invitation, error) {
	var inv models.Invitation
	tx, err := s.beginAuditedChange(ctx, nil)
	if err != nil {
		return inv, err
	}
	defer tx.Rollback()
	var adminID int
	err = tx.GetContext(ctx, &adminID, `SELECT id FROM users WHERE id=$1 AND role='admin' FOR SHARE`, sender)
	if errors.Is(err, sql.ErrNoRows) {
		return inv, storage.ErrNotWorkspaceAdmin
	}
	if err != nil {
		return inv, err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM workspace_invitations WHERE expires_at<=now()`); err != nil {
		return inv, err
	}
	err = tx.GetContext(ctx, &inv, `INSERT INTO workspace_invitations(sender_id,recipient,role,token_hash,team_id,team_role,project_id,project_role)
 VALUES($1,$2,$3,$4,NULLIF($5::int,0),$6,NULLIF($7::int,0),$8)
 ON CONFLICT DO NOTHING RETURNING `+invitationColumns, adminID, address, role, digest[:],
		access.TeamID, access.TeamRole, access.ProjectID, access.ProjectRole)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return inv, sql.ErrNoRows
	}
	if errors.Is(err, sql.ErrNoRows) {
		return inv, storage.ErrConflict
	}
	if err != nil {
		return inv, err
	}
	return inv, tx.Commit()
}

func (s *Storage) PendingInvitations(ctx context.Context, filter string, limit, offset int) ([]models.Invitation, int, error) {
	tx, err := s.db.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback()
	const from = ` FROM workspace_invitations WHERE expires_at>now() AND strpos(lower(recipient),lower($1))>0`
	var total int
	if err = tx.GetContext(ctx, &total, "SELECT count(*)"+from, filter); err != nil {
		return nil, 0, err
	}
	items := []models.Invitation{}
	if err = tx.SelectContext(ctx, &items, "SELECT "+invitationColumns+from+" ORDER BY created DESC,id LIMIT $2 OFFSET $3", filter, limit, offset); err != nil {
		return nil, 0, err
	}
	return items, total, tx.Commit()
}

func (s *Storage) CancelInvitation(ctx context.Context, id string) error {
	var found string
	return s.getAuditedChange(ctx, &found, `DELETE FROM workspace_invitations WHERE id::text=$1 RETURNING id`, id)
}

func (s *Storage) AcceptInvitation(ctx context.Context, digest [32]byte, username, password string) (models.User, error) {
	var user models.User
	tx, err := s.beginAuditedChange(audit.WithActor(ctx, username), nil)
	if err != nil {
		return user, err
	}
	defer tx.Rollback()
	// A single DELETE claims the invitation. Invalid links never start bcrypt.
	// On account creation failure the transaction restores the original link.
	var address, role, inviter string
	var access models.InvitationAccess
	err = tx.QueryRowContext(ctx, `DELETE FROM workspace_invitations i USING users u
 WHERE i.sender_id=u.id AND u.role='admin' AND i.token_hash=$1 AND i.expires_at>clock_timestamp()
 RETURNING i.recipient,CASE i.role WHEN 'organisation_admin' THEN 'admin' ELSE 'user' END,u.username,
    COALESCE(i.team_id,0),i.team_role,COALESCE(i.project_id,0),i.project_role`, digest[:]).Scan(&address, &role, &inviter,
		&access.TeamID, &access.TeamRole, &access.ProjectID, &access.ProjectRole)
	if err != nil {
		return user, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return user, err
	}
	err = tx.GetContext(ctx, &user, `INSERT INTO users(username,password_hash,role,email_address)
 VALUES($1,$2,$3,$4) RETURNING id,username,role`, strings.TrimSpace(username), string(hash), role, address)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return user, storage.ErrConflict
	}
	if err != nil {
		return user, err
	}
	// Attribute account creation to the recipient and delegated grants to
	// the administrator who selected them. Nothing comes from the signup body.
	if access.TeamID != 0 || access.ProjectID != 0 {
		if _, err = tx.ExecContext(ctx, `SELECT set_config('supermock.audit_actor',$1,true)`, inviter); err != nil {
			return user, err
		}
	}
	if access.TeamID != 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO team_members(team_id,user_id,role) VALUES($1,$2,$3)`,
			access.TeamID, user.ID, access.TeamRole); err != nil {
			return user, err
		}
	}
	if access.ProjectID != 0 {
		if _, err = tx.ExecContext(ctx, `INSERT INTO role_models(project_id,user_id,role) VALUES($1,$2,$3)`,
			access.ProjectID, user.ID, access.ProjectRole); err != nil {
			return user, err
		}
	}
	return user, tx.Commit()
}
