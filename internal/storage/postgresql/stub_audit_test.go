package postgresql

import (
	"context"
	"testing"
)

func TestStubAuditPaginationIsProjectScoped(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`CREATE TEMP TABLE stub_audit_events(id bigint,occurred_at timestamptz DEFAULT now(),project_id int,
		protocol text DEFAULT 'REST',stub_id int DEFAULT 1,stub_name text DEFAULT 'example',action text DEFAULT 'updated',
		changed_fields text[] DEFAULT '{response_body}',actor text);
		INSERT INTO stub_audit_events(id,project_id,actor) VALUES(5,2,'bob'),(4,1,'alice'),(2,2,NULL),(1,1,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	s := Storage{db: db}
	ctx := context.Background()
	page, err := s.StubAuditEvents(ctx, 1, 0, 1)
	if err != nil || len(page) != 1 || page[0].ID != 4 || page[0].Actor == nil || *page[0].Actor != "alice" || len(page[0].ChangedFields) != 1 || page[0].ChangedFields[0] != "response_body" {
		t.Fatal(page, err)
	}
	next, err := s.StubAuditEvents(ctx, 1, page[0].ID, 5)
	if err != nil || len(next) != 1 || next[0].ID != 1 || next[0].Actor != nil {
		t.Fatal(next, err)
	}
	empty, err := s.StubAuditEvents(ctx, 3, 0, 10)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatal(empty, err)
	}
}
