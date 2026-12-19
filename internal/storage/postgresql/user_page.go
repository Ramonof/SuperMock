package postgresql

import (
	"context"

	"SuperStub/internal/domain/models"
)

func (s *Storage) UserPage(ctx context.Context, filter string, limit, offset int) ([]models.User, int, error) {
	rows, err := s.db.QueryContext(ctx, `WITH matches AS (
		SELECT id,username,role FROM users WHERE strpos(lower(username), lower($1))>0
	)
	SELECT counts.total,COALESCE(u.id,0),COALESCE(u.username,''),COALESCE(u.role,'')
	FROM (SELECT count(*) AS total FROM matches) counts
	LEFT JOIN (SELECT * FROM matches ORDER BY id LIMIT NULLIF($2::int,0) OFFSET $3) u ON true
	ORDER BY u.id`, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	list := []models.User{}
	var total int
	for rows.Next() {
		var user models.User
		if err := rows.Scan(&total, &user.ID, &user.Username, &user.Role); err != nil {
			return nil, 0, err
		}
		if user.ID != 0 {
			list = append(list, user)
		}
	}
	return list, total, rows.Err()
}

// Apply consent in SQL before filtering and counting. Empty results must not
// reveal the existence of a private address through pagination metadata.
func (s *Storage) OrganisationMembers(ctx context.Context, filter string, limit, offset int) ([]models.OrganisationMember, int, error) {
	rows, err := s.db.QueryContext(ctx, `WITH visible AS (
        SELECT id, username, role, CASE WHEN share_directory_email THEN email_address ELSE '' END AS email FROM users
    ), matches AS (
        SELECT * FROM visible WHERE strpos(lower(username),lower($1))>0 OR strpos(lower(email),lower($1))>0
    )
    SELECT counts.total,COALESCE(u.id,0),COALESCE(u.username,''),COALESCE(u.role,''),COALESCE(u.email,'')
    FROM (SELECT count(*) AS total FROM matches) counts
    LEFT JOIN (SELECT * FROM matches ORDER BY id LIMIT $2 OFFSET $3) u ON true
    ORDER BY u.id`, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	members := []models.OrganisationMember{}
	var total int
	for rows.Next() {
		var m models.OrganisationMember
		if err := rows.Scan(&total, &m.ID, &m.Username, &m.Role, &m.Email); err != nil {
			return nil, 0, err
		}
		if m.ID != 0 {
			members = append(members, m)
		}
	}
	return members, total, rows.Err()
}
