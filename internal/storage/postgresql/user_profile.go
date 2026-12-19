package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) UserProfile(ctx context.Context, id int) (models.UserProfile, error) {
	var profile models.UserProfile
	err := s.db.GetContext(ctx, &profile, `SELECT id, username, role, email_address, marketing_opt_in FROM users WHERE id=$1`, id)
	return profile, err
}

func (s *Storage) UpdateUserProfile(ctx context.Context, id int, email string, optIn bool) (models.UserProfile, error) {
	var profile models.UserProfile
	err := s.getAuditedChange(ctx, &profile, `UPDATE users SET email_address=$2, marketing_opt_in=$3
		WHERE id=$1 RETURNING id, username, role, email_address, marketing_opt_in`, id, email, optIn)
	return profile, err
}
