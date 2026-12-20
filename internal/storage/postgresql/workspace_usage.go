package postgresql

import (
	"SuperStub/internal/domain/models"
	"context"
)

func (s *Storage) RecordMappingExport(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO workspace_usage AS u(period_start,bucket,exports)
 VALUES(date_trunc('month',now() AT TIME ZONE 'UTC')::date,-1,1)
 ON CONFLICT(period_start,bucket) DO UPDATE SET exports=u.exports+1`)
	return err
}

// Use a single MVCC snapshot for all counts, including overlapping team
// memberships and direct grants. Every table is scoped by the workspace DSN.
func (s *Storage) WorkspaceUsage(ctx context.Context, id string) (models.WorkspaceUsage, error) {
	var u models.WorkspaceUsage
	err := s.db.QueryRowContext(ctx, `WITH period AS (
   SELECT date_trunc('month',now() AT TIME ZONE 'UTC') AS start_at
 ), totals AS (
   SELECT COALESCE(sum(calls),0) AS calls, COALESCE(sum(exports),0) AS exports
   FROM workspace_usage,period WHERE period_start=start_at::date
 )
 SELECT instance_id::text,start_at AT TIME ZONE 'UTC',(start_at+interval '1 month') AT TIME ZONE 'UTC',
   totals.calls, totals.exports, (SELECT count(*) FROM users),
   (SELECT count(*) FROM workspace_invitations WHERE expires_at>now()),
   (SELECT count(*) FROM projects), (SELECT count(*) FROM source_directory),
   (SELECT count(DISTINCT project_id) FROM project_team_roles),
   (SELECT count(DISTINCT user_id) FROM role_models WHERE role IN ('read','write')),
   (SELECT count(DISTINCT user_id) FROM team_members),
   (SELECT count(*) FROM teams)
 FROM audit_export_identity CROSS JOIN period CROSS JOIN totals
 WHERE $1='self' OR instance_id::text=$1`, id).Scan(&u.ID, &u.CurrentPeriodStart, &u.CurrentPeriodEnd,
		&u.StubCalledCount, &u.ExportCalledCount, &u.OrganisationMemberCount, &u.InvitationCount,
		&u.TotalMockAPICount, &u.TotalDataSourceCount, &u.TeamMockAPICount, &u.CollaboratorCount, &u.TeamMemberCount, &u.TotalTeamCount)
	if err != nil {
		return models.WorkspaceUsage{}, err
	}
	u.CurrentPeriodStart = u.CurrentPeriodStart.UTC()
	u.CurrentPeriodEnd = u.CurrentPeriodEnd.UTC()
	u.TotalSeatCount = u.OrganisationMemberCount
	u.OwnMockAPICount = u.TotalMockAPICount - u.TeamMockAPICount
	return u, nil
}
