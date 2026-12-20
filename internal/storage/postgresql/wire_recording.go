package postgresql

import "context"

// The audit trigger records legacy and Cloud sessions in the same transaction.
// One snapshot avoids reporting a spurious transition during start or stop.
func (s *Storage) RecordingStatus(ctx context.Context, project int) (string, error) {
	var status string
	err := s.db.GetContext(ctx, &status, `SELECT CASE
 WHEN EXISTS(SELECT FROM project_proxy_recording WHERE project_id=$1) THEN 'Recording'
 WHEN EXISTS(SELECT FROM project_resource_audit_events WHERE project_id=$1
    AND resource_type='setting' AND resource_name='Proxy recording' AND action='deleted') THEN 'Stopped'
 ELSE 'NeverStarted' END`, project)
	return status, err
}
