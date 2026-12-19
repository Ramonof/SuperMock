package postgresql

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestWorkspaceResourceAudit(t *testing.T) {
	s := auditTestStorage(t, 96)
	ctx := audit.WithActor(context.Background(), "operator")
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	org, err := s.Organisation(ctx, "self")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RenameOrganisation(ctx, org.ID, "New org"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RenameOrganisation(ctx, org.ID, "New org"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SaveProject(ctx, models.Project{Name: "alpha"}); err != nil {
		t.Fatal(err)
	}
	key, err := s.CreateGitKey(ctx, "deploy", "git@example.org:team/private.git")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.RenameGitKey(ctx, key.ID, "renamed"); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteGitKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	conn, err := s.SaveDatabaseConnection(ctx, "", dbsource.Input{Config: dbsource.Config{Name: "db", Driver: "postgresql", Host: "internal.example", Port: 5432, Database: "private_db", Username: "private_reader"}, Password: "private-secret"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteDatabaseConnection(ctx, conn.ID); err != nil {
		t.Fatal(err)
	}
	d, err := s.CreateAuditDestination(ctx, auditTarget)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteAuditDestination(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuditDestination(ctx, auditTarget); err != nil {
		t.Fatal(err)
	}
	if _, err = s.execAuditedChange(ctx, `INSERT INTO project_openapi_git(project_id,repository,branch,file_path,public_key,key_envelope)
 VALUES(1,'private_git','main','private_file','private_key','secret')`); err != nil {
		t.Fatal(err)
	}
	projectRows, err := s.ProjectAuditEvents(ctx, 1, 0, 100, true)
	if err != nil || len(projectRows) != 1 || projectRows[0].ResourceType != "openapi_git_integration" {
		t.Fatal(projectRows, err)
	}
	var body []byte
	send := func(_ context.Context, _ models.AuditTarget, _ string, b []byte) error {
		body = bytes.Clone(b)
		return nil
	}
	n, err := s.DeliverWorkspaceAuditBatch(ctx, time.Minute, true, send)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"private", "internal.example", "secret", key.PublicKey, auditTarget.RoleARN} {
		if bytes.Contains(body, []byte(secret)) {
			t.Fatal("sensitive material in audit feed")
		}
	}
	var got []string
	for _, line := range bytes.Split(bytes.TrimSpace(body), []byte("\n")) {
		var event audit.ExportEvent
		if json.Unmarshal(line, &event) != nil || event.Organisation.Name != "New org" || event.Organisation.ID != org.ID {
			t.Fatal(event)
		}
		if event.Entity.Name != "demo" && event.Principal.Name != "operator" {
			t.Fatal(event)
		}
		got = append(got, event.Entity.Type+"/"+event.Action)
	}
	const want = "MOCK_API/CREATE ORGANISATION/UPDATE MOCK_API/CREATE KEY/CREATE KEY/UPDATE KEY/DELETE DATABASE_CONNECTION/CREATE DATABASE_CONNECTION/DELETE S3_AUDIT_SINK/CREATE S3_AUDIT_SINK/DELETE S3_AUDIT_SINK/CREATE OPENAPI_GIT_INTEGRATION/CREATE"
	if strings.Join(got, " ") != want || n != len(got) {
		t.Fatal(n, got)
	}
	if n, err = s.DeliverWorkspaceAuditBatch(ctx, time.Minute, true, send); err != nil || n != 0 {
		t.Fatal("delivery must not audit itself", n, err)
	}
}
