package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 112_workspace_usage.up.sql
var usageUp string

//go:embed 112_workspace_usage.down.sql
var usageDown string

func TestWorkspaceUsageMigration(t *testing.T) {
	tx := migrationTx(t, "sm_usage")
	execSQL(t, tx, `SET LOCAL TIME ZONE 'Pacific/Auckland';
 CREATE SCHEMA sm_usage_personal;
 CREATE TABLE workspace_accounts(personal_schema text);
 INSERT INTO workspace_accounts VALUES(NULL),('sm_usage_personal')`)
	schemas := []string{"", "sm_usage_personal."}
	for _, s := range schemas {
		execSQL(t, tx, "CREATE TABLE "+s+`rest_request_logs(id bigserial PRIMARY KEY,matched boolean,created_at timestamptz DEFAULT now())`)
	}
	for range 2 {
		for _, s := range schemas {
			execSQL(t, tx, "TRUNCATE "+s+"rest_request_logs; INSERT INTO "+s+`rest_request_logs(matched,created_at) VALUES
    (true,now()),(false,now()),(true,now()-interval '2 months'),(true,now()+interval '2 months')`)
		}
		execSQL(t, tx, usageUp)
		execSQL(t, tx, `INSERT INTO sm_usage_personal.rest_request_logs(matched) SELECT true FROM generate_series(1,65);
   INSERT INTO sm_usage_personal.rest_request_logs(id,matched) SELECT id,true FROM sm_usage_personal.rest_request_logs ON CONFLICT DO NOTHING;
   DELETE FROM sm_usage_personal.rest_request_logs; DELETE FROM rest_request_logs`)
		for i, s := range schemas {
			var calls int
			if err := tx.QueryRow("SELECT sum(calls) FROM " + s + "workspace_usage").Scan(&calls); err != nil || calls != 1+i*65 {
				t.Fatal(s, calls, err)
			}
		}
		execSQL(t, tx, usageDown)
	}
}
