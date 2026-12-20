package postgresql

import (
	"context"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"strings"
	"testing"
)

func TestPruneRestRequestLogs(t *testing.T) {
	s := auditTestStorage(t, 118)
	s.EnableWorkspaces("")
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
	exec("CREATE TABLE " + schema + ".rest_request_logs (LIKE rest_request_logs INCLUDING DEFAULTS)")
	exec("INSERT INTO workspace_accounts(user_id,username,personal_schema) VALUES(42,'isolated',$1)", child)
	tables := []string{"rest_request_logs", schema + ".rest_request_logs"}
	for _, table := range tables {
		exec("INSERT INTO " + table + `(project_id,method,path,status,matched,created_at) VALUES(1,'GET','/old',404,false,now()-interval '31 days'),(1,'GET','/recent',200,true,now()-interval '29 days')`)
	}
	for _, days := range []int{-1, 0, 3651} {
		if _, err := s.PruneRestRequestLogs(ctx, days); err == nil {
			t.Fatalf("accepted %d days", days)
		}
	}
	if n, err := s.PruneRestRequestLogs(ctx, 30); err != nil || n != 2 {
		t.Fatalf("deleted=%d err=%v", n, err)
	}
	for _, table := range tables {
		var paths []string
		if err := s.db.Select(&paths, "SELECT path FROM "+table); err != nil || len(paths) != 1 || paths[0] != "/recent" {
			t.Fatalf("%s: paths=%v err=%v", table, paths, err)
		}
	}
}
