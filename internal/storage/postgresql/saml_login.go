package postgresql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"SuperStub/internal/domain/models"
)

// SAML uses a reserved non-HTTPS namespace in the external identity table.
// The ordinary OIDC API accepts only HTTPS issuers. Both kinds of links
// participate in session revocation and the existing identity audit trail.
func (s *Storage) SAMLUser(ctx context.Context, issuer, subject string, provision bool) (models.User, int64, error) {
	if !strings.HasPrefix(issuer, "urn:supermock:saml:") || subject == "" {
		return models.User{}, 0, sql.ErrNoRows
	}
	user, link, err := s.UserByOIDC(ctx, issuer, subject)
	if !provision || !errors.Is(err, sql.ErrNoRows) {
		return user, link, err
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return user, 0, err
	}
	defer tx.Rollback()
	// Concurrent first logins converge on the same name. A conflicting
	// local account must never be silently linked, even after unlinking.
	id := sha256.Sum256([]byte(issuer + "\x00" + subject))
	name := fmt.Sprintf("saml-%x", id[:12])
	err = tx.GetContext(ctx, &user, `INSERT INTO users(username,password_hash,role)
 VALUES ($1,'!','user') ON CONFLICT(username) DO NOTHING RETURNING id,username,role`, name)
	if errors.Is(err, sql.ErrNoRows) {
		_ = tx.Rollback()
		return s.UserByOIDC(ctx, issuer, subject)
	}
	if err != nil {
		return models.User{}, 0, err
	}
	err = tx.GetContext(ctx, &link, `INSERT INTO oidc_links(user_id,issuer,subject) VALUES ($1,$2,$3) RETURNING id`, user.ID, issuer, subject)
	if err != nil {
		return models.User{}, 0, err
	}
	return user, link, tx.Commit()
}
