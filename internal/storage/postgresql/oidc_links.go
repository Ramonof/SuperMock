package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/lib/pq"
)

func (s *Storage) OIDCLink(ctx context.Context, userID int) (models.OIDCLink, error) {
	var link models.OIDCLink
	err := s.db.GetContext(ctx, &link, `SELECT id,issuer,subject FROM oidc_links WHERE user_id=$1`, userID)
	return link, err
}

func (s *Storage) LinkOIDC(ctx context.Context, userID int, issuer, subject string) (models.OIDCLink, error) {
	var link models.OIDCLink
	err := s.db.GetContext(ctx, &link, `INSERT INTO oidc_links(user_id,issuer,subject) VALUES ($1,$2,$3)
		ON CONFLICT (user_id) DO UPDATE SET subject=EXCLUDED.subject
		WHERE oidc_links.issuer=EXCLUDED.issuer AND oidc_links.subject=EXCLUDED.subject
		RETURNING id,issuer,subject`, userID, issuer, subject)
	var pg *pq.Error
	if errors.Is(err, sql.ErrNoRows) || errors.As(err, &pg) && pg.Code == "23505" {
		return link, storage.ErrConflict
	}
	if errors.As(err, &pg) && pg.Code == "23503" {
		return link, sql.ErrNoRows
	}
	return link, err
}

func (s *Storage) UnlinkOIDC(ctx context.Context, userID int, linkID int64) error {
	var deleted int64
	return s.db.QueryRowContext(ctx, `DELETE FROM oidc_links WHERE user_id=$1 AND id=$2 RETURNING id`, userID, linkID).Scan(&deleted)
}

func (s *Storage) UserByOIDC(ctx context.Context, issuer, subject string) (models.User, int64, error) {
	var user models.User
	var linkID int64
	err := s.db.QueryRowContext(ctx, `SELECT u.id,u.username,u.role,l.id FROM users u
		JOIN oidc_links l ON l.user_id=u.id WHERE l.issuer=$1 AND l.subject=$2`, issuer, subject).
		Scan(&user.ID, &user.Username, &user.Role, &linkID)
	return user, linkID, err
}

func (s *Storage) UserByOIDCLink(ctx context.Context, userID int, linkID int64) (models.User, error) {
	var user models.User
	err := s.db.GetContext(ctx, &user, `SELECT u.id,u.username,u.role FROM users u
		JOIN oidc_links l ON l.user_id=u.id WHERE u.id=$1 AND l.id=$2`, userID, linkID)
	return user, err
}
