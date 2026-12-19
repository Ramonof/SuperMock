package postgresql

import (
	"context"
	"database/sql"
	"errors"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func (s *Storage) APITokenOwner(ctx context.Context, digest [32]byte) (models.APITokenOwner, error) {
	var owner models.APITokenOwner
	err := s.db.GetContext(ctx, &owner, `SELECT u.id,u.username,u.role,t.id AS token_id,coalesce(t.oidc_link_id,0) AS link_id
		FROM user_api_tokens t JOIN users u ON u.id=t.user_id WHERE t.token_hash=$1`, digest[:])
	return owner, err
}

func (s *Storage) APITokenStatus(ctx context.Context, userID int) (models.APITokenStatus, error) {
	var status models.APITokenStatus
	err := s.db.GetContext(ctx, &status, `SELECT id,created_at,oidc_link_id IS NOT NULL AS linked FROM user_api_tokens WHERE user_id=$1`, userID)
	return status, err
}

func (s *Storage) RotateAPIToken(ctx context.Context, userID int, linkID, tokenID int64, digest [32]byte) (models.APITokenStatus, error) {
	var status models.APITokenStatus
	var err error
	if tokenID != 0 {
		// Rotation with an API token must never recreate an already revoked key
		// or detach it from the original SSO link.
		err = s.db.GetContext(ctx, &status, `UPDATE user_api_tokens SET id=DEFAULT,token_hash=$3,created_at=now()
			WHERE user_id=$1 AND id=$2 RETURNING id,created_at,oidc_link_id IS NOT NULL AS linked`, userID, tokenID, digest[:])
	} else {
		err = s.db.GetContext(ctx, &status, `INSERT INTO user_api_tokens(user_id,oidc_link_id,token_hash)
			SELECT $1,NULLIF($2::bigint,0),$3 WHERE $2=0 OR EXISTS(SELECT 1 FROM oidc_links WHERE id=$2 AND user_id=$1)
			ON CONFLICT(user_id) DO UPDATE SET id=excluded.id, token_hash=excluded.token_hash,
				created_at=excluded.created_at,oidc_link_id=excluded.oidc_link_id
			RETURNING id,created_at,oidc_link_id IS NOT NULL AS linked`, userID, linkID, digest[:])
	}
	if errors.Is(err, sql.ErrNoRows) {
		return status, storage.ErrConflict
	}
	return status, err
}

func (s *Storage) RevokeAPIToken(ctx context.Context, userID int, tokenID int64) error {
	var deleted int64
	return s.db.QueryRowContext(ctx, `DELETE FROM user_api_tokens WHERE user_id=$1 AND id=$2 RETURNING id`, userID, tokenID).Scan(&deleted)
}
