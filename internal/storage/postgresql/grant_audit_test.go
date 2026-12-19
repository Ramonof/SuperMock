package postgresql

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestAuditGrantDelivery(t *testing.T) {
	s := auditTestStorage(t, 96)
	ctx := audit.WithActor(context.Background(), "manager")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	_, err := s.db.Exec(`INSERT INTO users(username,role,password_hash) VALUES('alice','user','');
 INSERT INTO teams(name) VALUES('QA')`)
	must(err)
	must(s.SetTeamMember(ctx, 1, 1, true))
	must(s.SetProjectRole(ctx, 1, "user", 1, "read"))
	must(s.SetProjectRole(ctx, 1, "user", 1, "read"))
	must(s.SetProjectRole(ctx, 1, "user", 1, "write"))
	must(s.SetProjectRole(ctx, 1, "team", 1, "admin"))
	must(s.SetProjectRole(ctx, 1, "workspace", 0, "read"))
	must(s.SetProjectRole(ctx, 1, "workspace", 0, ""))
	body := "sku\ntea\n"
	_, err = s.SaveCSVSource(ctx, 1, "stock", models.CSVSourceChange{Contents: &body}, false)
	must(err)
	must(s.SetSourceRole(ctx, 1, "team", 1, "viewer"))
	must(s.SetSourceRole(ctx, 1, "team", 1, ""))
	key, err := s.CreateGitKey(ctx, "deploy", "git@example.org:team/api.git")
	must(err)
	must(s.SetGitKeyAccess(ctx, key.ID, "user", 1, true))
	must(s.SetGitKeyAccess(ctx, key.ID, "user", 1, false))
	must(s.SetTeamMember(ctx, 1, 1, false))
	if _, err = s.db.Exec(`UPDATE teams SET name='renamed' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	_, err = s.CreateAuditDestination(ctx, auditTarget)
	must(err)
	var grants []string
	_, err = s.DeliverWorkspaceAuditBatch(ctx, time.Minute, true, func(_ context.Context, _ models.AuditTarget, _ string, data []byte) error {
		for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
			var e audit.ExportEvent
			must(json.Unmarshal(line, &e))
			if !strings.HasPrefix(e.Action, "ACL_") {
				if e.Subject != nil || e.Permission != nil {
					t.Fatal(e)
				}
				continue
			}
			if e.Subject == nil || e.Subject.ID == "" || e.Permission == nil || len(e.Permission.Permissions) != 1 || e.Principal.Name != "manager" {
				t.Fatal(e)
			}
			rule := e.Permission.Permissions[0]
			if rule.ID != e.Entity.Type+":"+rule.FriendlyID {
				t.Fatal(rule)
			}
			grants = append(grants, strings.Join([]string{e.Entity.Name, e.Action, e.Subject.Type, e.Subject.Name, rule.FriendlyID}, "/"))
		}
		return nil
	})
	must(err)
	want := []string{
		"QA/ACL_GRANT/USER/alice/member",
		"demo/ACL_GRANT/USER/alice/read",
		"demo/ACL_REVOKE/USER/alice/read",
		"demo/ACL_GRANT/USER/alice/write",
		"demo/ACL_GRANT/TEAM/QA/admin",
		"demo/ACL_GRANT/ORGANISATION/SuperMock/read",
		"demo/ACL_REVOKE/ORGANISATION/SuperMock/read",
		"stock/ACL_GRANT/TEAM/QA/viewer",
		"stock/ACL_REVOKE/TEAM/QA/viewer",
		"deploy/ACL_GRANT/USER/alice/use",
		"deploy/ACL_REVOKE/USER/alice/use",
		"QA/ACL_REVOKE/USER/alice/member",
	}
	if !slices.Equal(grants, want) {
		t.Fatal(grants)
	}
	if rows, err := s.ProjectAuditEvents(ctx, 1, 0, 50, true); err != nil || len(rows) != 1 || rows[0].ResourceType != "data_source" {
		t.Fatal(rows, err)
	}
}

func TestWorkspaceAuditMigrationRoundTrip(t *testing.T) {
	s := auditTestStorage(t, 96)
	ctx := context.Background()
	migrate := func(file string) {
		t.Helper()
		data, err := os.ReadFile("../../../migrations/" + file + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.db.Exec(string(data)); err != nil {
			t.Fatal(file, err)
		}
	}
	files := []string{"93_workspace_audit_destination", "94_workspace_audit_events", "95_identity_audit", "96_access_audit"}
	for i := len(files) - 1; i >= 0; i-- {
		migrate(files[i] + ".down")
	}
	for _, file := range files {
		migrate(file + ".up")
	}
	if _, err := s.CreateAuditDestination(ctx, auditTarget); err != nil {
		t.Fatal(err)
	}
}
