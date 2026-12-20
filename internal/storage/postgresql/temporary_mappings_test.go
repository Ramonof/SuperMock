package postgresql

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

func TestTemporaryMappingWorkspaceMigration(t *testing.T) {
	s := auditTestStorage(t, 106)
	child := "sm_personal_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	schema := pq.QuoteIdentifier(child)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA " + schema)
	defer s.db.Exec("DROP SCHEMA " + schema + " CASCADE")
	exec("CREATE TABLE " + schema + ".projects(id int primary key); INSERT INTO " + schema + ".projects VALUES(1); CREATE TABLE " + schema + ".reststubs(project_id int,mapping_uuid uuid,response_body text)")
	exec("INSERT INTO workspace_accounts(user_id,username,personal_schema) VALUES(42,'isolated',$1)", child)
	exec("INSERT INTO " + schema + ".reststubs VALUES(1,gen_random_uuid(),'original')")
	migration := func(direction string) string {
		t.Helper()
		b, err := os.ReadFile("../../../migrations/107_temporary_mappings." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	exec(migration("up"))
	exec("UPDATE " + schema + ".reststubs SET mapping_temporary=true,response_body='temporary'")
	exec("UPDATE " + schema + ".reststubs SET mapping_temporary=true,response_body='changed'")
	var ok bool
	if err := s.db.Get(&ok, "SELECT NOT EXISTS(SELECT FROM rest_mapping_defaults) AND (SELECT snapshot->>'response_body'='original' FROM "+schema+".rest_mapping_defaults)"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if _, err := s.db.Exec(migration("down")); err == nil {
		t.Fatal("downgrade lost defaults")
	}
	exec("UPDATE " + schema + ".reststubs SET mapping_temporary=false")
	exec(migration("down"))
	exec(migration("up"))
	if err := s.db.Get(&ok, "SELECT NOT mapping_temporary AND response_body='changed' FROM "+schema+".reststubs"); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func temporaryTestStub(t *testing.T, s *Storage, project int, path string, temp bool) models.RestStub {
	t.Helper()
	stub, err := s.SaveStub(context.Background(), models.RestStub{ProjectId: project, MappingUUID: uuid.NewString(), MappingTemporary: temp, Name: path, Method: "GET", Path: path, Type: "text", ResponseBody: "base", ResponseStatus: 200, ResponseHeaders: "{}", ResponseSequence: "[]", QueryParams: "{}"})
	if err != nil || stub.MappingTemporary != temp {
		t.Fatal(stub, err)
	}
	return stub
}

func TestTemporaryMappingHistory(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := context.Background()
	stub := temporaryTestStub(t, s, 1, "/test", false)
	stub.MappingTemporary = true
	stub.ResponseBody = "changed"
	if _, err := s.UpdateStub(ctx, stub); err != nil {
		t.Fatal(err)
	}
	var version int64
	if err := s.db.Get(&version, "SELECT max(id) FROM project_versions WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	head, err := s.RestoreVersionAsset(ctx, 1, version, models.VersionRestore{Head: version, Asset: "rest_stub", Key: "1", Side: "before"})
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.Stub(ctx, "1", "1")
	if err != nil || row.MappingTemporary || row.ResponseBody != "base" {
		t.Fatal(row, err)
	}
	if _, err = s.RestoreVersionAsset(ctx, 1, version, models.VersionRestore{Head: head, Asset: "rest_stub", Key: "1", Side: "after"}); err != nil {
		t.Fatal(err)
	}
	row, err = s.Stub(ctx, "1", "1")
	if err != nil || !row.MappingTemporary || row.ResponseBody != "changed" {
		t.Fatal(row, err)
	}
	var body string
	if err = s.db.Get(&body, "SELECT snapshot->>'response_body' FROM rest_mapping_defaults WHERE project_id=1"); err != nil || body != "base" {
		t.Fatal(body, err)
	}
	if err = s.DeleteAllMappings(ctx, 1); err != nil {
		t.Fatal(err)
	}
	var n int
	if err = s.db.Get(&n, "SELECT count(*) FROM rest_mapping_defaults"); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func TestTemporaryMappingResetAtomic(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := audit.WithActor(context.Background(), "resetter")
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES('other')"); err != nil {
		t.Fatal(err)
	}
	base := temporaryTestStub(t, s, 1, "/base", false)
	temporaryTestStub(t, s, 1, "/discard", true)
	other := temporaryTestStub(t, s, 2, "/discard", true)
	base.MappingTemporary = true
	base.Path = "/moved"
	base.Name = "moved"
	if _, err := s.UpdateStub(context.Background(), base); err != nil {
		t.Fatal(err)
	}
	conflict := temporaryTestStub(t, s, 1, "/base", false)
	if _, err := s.db.Exec("INSERT INTO rest_request_logs(project_id,stub_id,method,path,status,matched) VALUES(1,$1,'GET','/moved',200,true)", base.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ResetMappings(ctx, 1); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	var ok bool
	if err := s.db.Get(&ok, `SELECT (SELECT count(*) FROM reststubs WHERE project_id=1 AND mapping_temporary)=2 AND
    EXISTS(SELECT FROM rest_mapping_defaults WHERE project_id=1) AND NOT EXISTS(SELECT FROM project_versions WHERE actor='resetter')`); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.DeleteMapping(context.Background(), 1, conflict.MappingUUID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.ResetMappings(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.db.Get(&ok, `SELECT EXISTS(SELECT FROM rest_request_logs l JOIN reststubs r ON l.stub_id=r.id WHERE r.mapping_uuid=$1 AND r.path='/base' AND l.path='/moved')
    AND EXISTS(SELECT FROM reststubs WHERE mapping_uuid=$2 AND project_id=2 AND mapping_temporary)
    AND (SELECT count(*) FROM project_versions WHERE actor='resetter')=1
    AND (SELECT count(*) FROM project_audit_events WHERE actor='resetter')=2`, base.MappingUUID, other.MappingUUID); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestTemporaryMappingSaveProjectAndAudit(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := audit.WithActor(context.Background(), "persist")
	if _, err := s.db.Exec("INSERT INTO projects(name) VALUES('other')"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/first", "/second"} {
		temporaryTestStub(t, s, 1, path, true)
	}
	temporaryTestStub(t, s, 1, "/keep", false)
	temporaryTestStub(t, s, 2, "/other", true)
	if _, err := s.db.Exec(`CREATE FUNCTION skip_save() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN IF OLD.name='/second' THEN RETURN NULL; END IF; RETURN NEW; END $$;
 CREATE TRIGGER skip_save BEFORE UPDATE ON reststubs FOR EACH ROW EXECUTE FUNCTION skip_save()`); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveMappings(ctx, 1, nil); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	var count int
	if err := s.db.Get(&count, "SELECT count(*) FROM reststubs WHERE mapping_temporary"); err != nil || count != 3 {
		t.Fatal(count, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER skip_save ON reststubs"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.SaveMappings(ctx, 1, nil); err != nil {
			t.Fatal(err)
		}
	}
	var ok bool
	if err := s.db.Get(&ok, `SELECT
   NOT EXISTS(SELECT FROM reststubs WHERE project_id=1 AND mapping_temporary)
   AND EXISTS(SELECT FROM reststubs WHERE project_id=2 AND mapping_temporary)
   AND (SELECT count(*) FROM project_versions WHERE actor='persist')=1
   AND (SELECT count(*) FROM project_audit_events WHERE actor='persist' AND changed_fields=ARRAY['mapping_temporary'])=2`); err != nil || !ok {
		t.Fatal(ok, err)
	}
}

func TestTemporaryMappingProjectTransfer(t *testing.T) {
	s := auditTestStorage(t, 107)
	ctx := context.Background()
	if _, err := s.db.Exec("INSERT INTO users(username,password_hash,role) VALUES('test','','user')"); err != nil {
		t.Fatal(err)
	}
	row := temporaryTestStub(t, s, 1, "/stock", true)
	id, rows, err := s.CreateWireProject(ctx, "Copy", 1, []models.RestStub{row})
	if err != nil || len(rows) != 1 || !rows[0].MappingTemporary || rows[0].MappingUUID == row.MappingUUID {
		t.Fatal(id, rows, err)
	}
	ok := func([]models.RestStub) error { return nil }
	row.MappingTemporary = false
	row.ResponseBody = "new base"
	saved, err := s.ReplaceWireMappings(ctx, id, []models.RestStub{row}, ok)
	if err != nil || len(saved) != 1 || saved[0].MappingTemporary || saved[0].ID != rows[0].ID {
		t.Fatal(saved, err)
	}
	row.MappingTemporary = true
	row.ResponseBody = "test"
	if _, err = s.ReplaceWireMappings(ctx, id, []models.RestStub{row}, ok); err != nil {
		t.Fatal(err)
	}
	if err = s.ResetMappings(ctx, id); err != nil {
		t.Fatal(err)
	}
	got, err := s.MappingByKey(ctx, id, rows[0].MappingUUID)
	if err != nil || got.ResponseBody != "new base" || got.MappingTemporary {
		t.Fatal(got, err)
	}
}
