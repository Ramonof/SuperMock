package postgresql

import (
	"testing"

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
