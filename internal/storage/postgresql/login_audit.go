package postgresql

import "context"

func (s *Storage) RecordLogin(ctx context.Context, id int, username string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workspace_audit_events(entity_type,entity_id,entity_name,action,actor)
 VALUES('USER',$1::integer::text,$2,'LOGIN',$2)`, id, username)
	return err
}
