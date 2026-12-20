package postgresql

import (
	"context"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestJournalStateSnapshot(t *testing.T) {
	s := auditTestStorage(t, 108)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES ('other');
 INSERT INTO project_state_settings(project_id,default_context_expression) VALUES (1,'{{request.headers.Session}}');
 INSERT INTO dynamic_state_values(project_id,context_name,state_key,value) VALUES (1,'a','status','ready'), (2,'a','status','other');
 INSERT INTO dynamic_state_values(project_id,context_name,state_key,value) SELECT 1,i::text,'noise','ignore' FROM generate_series(1,10001) i`); err != nil {
		t.Fatal(err)
	}
	expr, values, err := s.JournalStateSnapshot(ctx, 1, []string{"status"})
	if err != nil || expr != "{{request.headers.Session}}" || len(values) != 1 || values[models.StateAddress{Context: "a", Key: "status"}] != "ready" {
		t.Fatal(expr, values, err)
	}
	if _, partial, err := s.JournalStateSnapshot(ctx, 1, []string{"noise"}); err == nil || partial != nil {
		t.Fatal(len(partial), err)
	}
	expr, values, err = s.JournalStateSnapshot(ctx, 2, []string{"status"})
	if err != nil || expr != "" || len(values) != 1 || values[models.StateAddress{Context: "a", Key: "status"}] != "other" {
		t.Fatal(expr, values, err)
	}
}
