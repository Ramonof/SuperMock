package postgresql

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestWorkspaceIdentityAudit(t *testing.T) {
	s := auditTestStorage(t, 98)
	ctx := audit.WithActor(context.Background(), "manager")
	u, err := s.CreateUser(ctx, "alice", "private-password", "user")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.RecordLogin(ctx, u.ID, u.Username); err != nil {
		t.Fatal(err)
	}
	self := audit.WithActor(context.Background(), u.Username)
	if _, err = s.UpdateUserProfile(self, u.ID, "private@example.org", true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateUserProfile(self, u.ID, "private@example.org", true, nil); err != nil {
		t.Fatal(err)
	}
	team, err := s.SaveTeam(ctx, 0, "team")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetTeamMember(ctx, team.ID, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = s.SetTeamMember(ctx, team.ID, u.ID, true); err != nil {
		t.Fatal(err)
	}
	if err = s.SetTeamMember(ctx, team.ID, u.ID, false); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteTeam(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	link, err := s.LinkOIDC(ctx, u.ID, "https://private.example", "private-subject")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.LinkOIDC(ctx, u.ID, "https://private.example", "private-subject"); err != nil {
		t.Fatal(err)
	}
	var digest [32]byte
	copy(digest[:], "private-digest")
	first, err := s.RotateAPIToken(self, u.ID, link.ID, 0, digest)
	if err != nil {
		t.Fatal(err)
	}
	digest[0]++
	if _, err = s.RotateAPIToken(self, u.ID, link.ID, first.ID, digest); err != nil {
		t.Fatal(err)
	}
	if err = s.UnlinkOIDC(ctx, u.ID, link.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteRegularUser(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuditDestination(ctx, auditTarget); err != nil {
		t.Fatal(err)
	}
	var got []string
	_, err = s.DeliverWorkspaceAuditBatch(ctx, time.Minute, true, func(_ context.Context, _ models.AuditTarget, _ string, body []byte) error {
		if bytes.Contains(body, []byte("private")) || bytes.Contains(body, []byte("token_hash")) || bytes.Contains(body, []byte("$2a$")) {
			t.Fatal("account secret or contact information in export")
		}
		for _, line := range bytes.Split(bytes.TrimSpace(body), []byte("\n")) {
			var event audit.ExportEvent
			if err := json.Unmarshal(line, &event); err != nil {
				t.Fatal(err)
			}
			if event.Entity.Type == "MOCK_API" || event.Entity.Type == "S3_AUDIT_SINK" {
				continue
			}
			if strings.HasPrefix(event.Action, "ACL_") && strings.Join(event.ChangedFields, "") != "members/1" {
				t.Fatal(event)
			}
			action := event.Entity.Type + "/" + event.Action + "/" + event.Principal.Name
			if event.Entity.Type == "USER" && len(event.ChangedFields) != 0 {
				action += "/" + event.ChangedFields[0]
			}
			got = append(got, action)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"USER/CREATE/manager", "USER/LOGIN/alice", "USER/UPDATE/alice", "TEAM/CREATE/manager", "TEAM/ACL_GRANT/manager",
		"TEAM/ACL_REVOKE/manager", "TEAM/DELETE/manager", "USER/UPDATE/manager/oidc_link", "API_KEY/CREATE/alice", "API_KEY/UPDATE/alice",
		"USER/UPDATE/manager/oidc_link", "API_KEY/DELETE/manager", "USER/DELETE/manager"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatal(got)
	}
	if rows, err := s.ProjectAuditEvents(ctx, 1, 0, 20, true); err != nil || len(rows) != 0 {
		t.Fatal("leaked identity events into the project", rows, err)
	}
}
