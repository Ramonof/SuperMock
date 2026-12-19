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
