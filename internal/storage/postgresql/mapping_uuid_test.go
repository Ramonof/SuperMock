package postgresql

import (
	"context"
	"os"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

func TestMappingUUIDUpgrade(t *testing.T) {
	s := auditTestStorage(t, 105)
	ctx := context.Background()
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
	exec("CREATE TABLE " + schema + ".reststubs(project_id int, id int); INSERT INTO " + schema + ".reststubs VALUES(1,1),(1,2)")
	exec("INSERT INTO workspace_accounts(user_id,username,personal_schema) VALUES(42,'isolated',$1)", child)
	exec("INSERT INTO reststubs(project_id,name,path,method,type,response_headers,response_body,response_status,response_sequence,query_params) VALUES(1,'one','/one','GET','text','{}','one',200,'[]','{}'),(1,'two','/two','GET','text','{}','two',200,'[]','{}')")
	var original int64
	if err := s.db.Get(&original, "SELECT max(id) FROM project_versions WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	for _, direction := range []string{"up", "down", "up"} {
		data, err := os.ReadFile("../../../migrations/106_mapping_uuid." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		exec(string(data))
		for _, table := range []string{"reststubs", schema + ".reststubs"} {
			var count int
			if direction == "down" {
				if err := s.db.Get(&count, `SELECT count(*) FROM pg_attribute WHERE attrelid=$1::regclass AND attname='mapping_uuid'`, table); err != nil || count != 0 {
					t.Fatal(table, count, err)
				}
			} else if err := s.db.Get(&count, "SELECT count(DISTINCT mapping_uuid) FROM "+table); err != nil || count != 2 {
				t.Fatal(table, count, err)
			}
		}
	}
	row, err := s.Stub(ctx, "1", "1")
	if err != nil || uuid.Validate(row.MappingUUID) != nil {
		t.Fatal(row, err)
	}
	if _, err = s.db.Exec("UPDATE reststubs SET mapping_uuid=$1 WHERE id=2", row.MappingUUID); err == nil {
		t.Fatal("duplicate UUID accepted")
	}
	exec("DELETE FROM reststubs WHERE id=1")
	var head int64
	if err = s.db.Get(&head, "SELECT max(id) FROM project_versions WHERE project_id=1"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RestoreVersionAsset(ctx, 1, original, models.VersionRestore{Head: head, Asset: "rest_stub", Key: "1", Side: "after"}); err != nil {
		t.Fatal(err)
	}
	restored, err := s.Stub(ctx, "1", "1")
	if err != nil || uuid.Validate(restored.MappingUUID) != nil || restored.Name != "one" {
		t.Fatal(restored, err)
	}
}
