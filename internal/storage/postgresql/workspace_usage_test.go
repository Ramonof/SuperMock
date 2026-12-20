package postgresql

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func TestWorkspaceUsageCounters(t *testing.T) {
	s := auditTestStorage(t, 112)
	ctx := t.Context()
	entry := models.RestRequestLog{ProjectID: 1, Method: "GET", Path: "/one", Status: 200, Matched: true}
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordGrpcRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	entry.Matched = false
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.RecordMappingExport(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("DELETE FROM projects WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	var calls, exports int
	if err := s.db.QueryRow("SELECT sum(calls),sum(exports) FROM workspace_usage").Scan(&calls, &exports); err != nil || calls != 2 || exports != 2 {
		t.Fatal(calls, exports, err)
	}
}

func TestWorkspaceUsageInventory(t *testing.T) {
	s := auditTestStorage(t, 112)
	ctx := t.Context()
	_, err := s.db.Exec(`SET TIME ZONE 'America/New_York';
 INSERT INTO users(username,password_hash,role) VALUES('owner','','admin'),('reader','','user');
 INSERT INTO projects(name) VALUES ('other');
 INSERT INTO role_models(user_id,project_id,role) VALUES(2,1,'write'),(2,2,'read'),(1,2,'admin');
 INSERT INTO teams(name) VALUES ('first'),('second');
 INSERT INTO team_members(team_id,user_id) VALUES(1,2),(2,2);
 INSERT INTO project_team_roles(project_id,team_id,role) VALUES(1,1,'read'),(1,2,'admin');
 INSERT INTO project_csv_sources(project_id,name,contents,columns,row_count) VALUES (1,'Stock','id',ARRAY['id'],0);
 INSERT INTO workspace_invitations(sender_id,recipient,role,token_hash,expires_at)
 VALUES(1,'expired@example.org','organisation_member',decode(repeat('00',32),'hex'),now()-interval '1 day'),
 (1,'open@example.org','organisation_member',decode(repeat('01',32),'hex'),now()+interval '1 day');
 INSERT INTO workspace_usage(period_start,bucket,calls,exports) VALUES
 (date_trunc('month',now() AT TIME ZONE 'UTC')::date,1,2,3),
 (date_trunc('month',now() AT TIME ZONE 'UTC')::date,2,5,7),
 ((date_trunc('month',now() AT TIME ZONE 'UTC')-interval '1 month')::date,1,99,99)`)
	if err != nil {
		t.Fatal(err)
	}
	u, err := s.WorkspaceUsage(ctx, "self")
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.CurrentPeriodStart.Day() != 1 || u.CurrentPeriodStart.Hour() != 0 || u.CurrentPeriodStart.Location() != time.UTC || !u.CurrentPeriodEnd.Equal(u.CurrentPeriodStart.AddDate(0, 1, 0)) || u.StubCalledCount != 7 || u.ExportCalledCount != 10 ||
		u.TotalMockAPICount != 2 || u.OwnMockAPICount != 1 || u.TeamMockAPICount != 1 || u.TotalTeamCount != 2 || u.TeamMemberCount != 1 || u.CollaboratorCount != 1 || u.OrganisationMemberCount != 2 || u.TotalSeatCount != 2 || u.SeatLimit != nil || u.InvitationCount != 1 || u.TotalDataSourceCount != 1 {
		t.Fatalf("%+v", u)
	}
	if got, err := s.WorkspaceUsage(ctx, u.ID); err != nil || got != u {
		t.Fatal(got, err)
	}
	if _, err := s.WorkspaceUsage(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
