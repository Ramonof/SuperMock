package postgresql

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"context"
)

func (s *Storage) StartOIDCLogin(ctx context.Context, login models.OIDCLogin) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize the capacity check across replicas. Never evict live sessions.
	if _, err := tx.ExecContext(ctx, `LOCK TABLE oidc_logins IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM oidc_logins WHERE expires_at<=now()`); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO oidc_logins(state,challenge,nonce,issuer,client_id,redirect_uri)
		SELECT $1,$2,$3,$4,$5,$6 WHERE (SELECT count(*) FROM oidc_logins)<10000`,
		login.State, login.Challenge, login.Nonce, login.Issuer, login.ClientID, login.RedirectURI)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storage.ErrConflict
	}
	return tx.Commit()
}

// A wrong verifier cannot cancel a legitimate login. A successful claim is
// consumed before contacting the provider, even when token exchange fails.
func (s *Storage) ConsumeOIDCLogin(ctx context.Context, login models.OIDCLogin) (string, error) {
	var nonce string
	err := s.db.QueryRowContext(ctx, `DELETE FROM oidc_logins WHERE state=$1 AND challenge=$2
		AND issuer=$3 AND client_id=$4 AND redirect_uri=$5 AND expires_at>now() RETURNING nonce`,
		login.State, login.Challenge, login.Issuer, login.ClientID, login.RedirectURI).Scan(&nonce)
	return nonce, err
}
