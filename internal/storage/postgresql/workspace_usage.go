package postgresql

import "context"

func (s *Storage) RecordMappingExport(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workspace_usage AS u(period_start,bucket,exports)
 VALUES(date_trunc('month',now() AT TIME ZONE 'UTC')::date,-1,1)
 ON CONFLICT(period_start,bucket) DO UPDATE SET exports=u.exports+1`)
	return err
}
