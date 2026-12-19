package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"regexp"
	"testing"

	"SuperStub/internal/audit"
)

func TestExportProjectAudit(t *testing.T) {
	s := auditTestStorage(t, 92)
	_, err := s.db.Exec(`INSERT INTO stub_audit_events(project_id,protocol,stub_id,stub_name,action)
		VALUES(1,'REST',7,'greeting','created'),(2,'gRPC',7,'other','deleted');
		INSERT INTO project_resource_audit_events(project_id,resource_type,resource_name,action,changed_fields,actor)
		SELECT 1,'data_source','a/b','updated','{contents}','alice' FROM generate_series(1,205)`)
	if err != nil {
		t.Fatal(err)
	}
	read := func(project int, all bool) []audit.ExportEvent {
		t.Helper()
		var events []audit.ExportEvent
		err := s.ExportProjectAudit(context.Background(), project, all, func(event audit.ExportEvent) error {
			events = append(events, event)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return events
	}
	all := read(1, true)
	if len(all) != 206 || !reflect.DeepEqual(all, read(1, true)) || !reflect.DeepEqual(all[:1], read(1, false)) {
		t.Fatal("expected a stable, complete project export and a stub-only subset")
	}
	first, last := all[0], all[len(all)-1]
	if first.Parent.Name != "demo" || first.Entity.Type != "STUB_MAPPING" || first.Entity.ID != "1/REST/7" ||
		first.Principal.Type != "UNKNOWN" || first.ClientType != "UNKNOWN" || first.Action != "CREATE" ||
		last.Entity.ID != "1/data_source/a%2Fb" || last.Principal.ID != "alice" || last.Entity.Type != "DATA_SOURCE" ||
		len(last.ChangedFields) != 1 || last.ChangedFields[0] != "contents" || last.Action != "UPDATE" {
		t.Fatal(first, last)
	}
	seen := make(map[string]bool)
	id := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	for _, e := range all {
		if !id.MatchString(e.EventID) || seen[e.EventID] || e.Parent.ID != "1" || e.Organisation.ID != first.Organisation.ID || e.Timestamp.IsZero() {
			t.Fatal(e)
		}
		seen[e.EventID] = true
	}
	if rows := read(2, true); len(rows) != 1 || rows[0].Action != "DELETE" || seen[rows[0].EventID] || rows[0].Parent.Name != "Project #2" {
		t.Fatal(rows)
	}
	ctx := context.Background()
	org, err := s.Organisation(ctx, "self")
	if err != nil || org.ID != first.Organisation.ID || org.Name != "SuperMock" {
		t.Fatal(org, err)
	}
	if _, err = s.RenameOrganisation(ctx, "other", "wrong"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = s.RenameOrganisation(ctx, org.ID, "Example Ltd"); err != nil {
		t.Fatal(err)
	}
	updated, err := s.Organisation(ctx, org.ID)
	if err != nil || updated.ID != org.ID || updated.Name != "Example Ltd" {
		t.Fatal(updated, err)
	}
	renamed := read(1, true)[0]
	if renamed.Organisation.Name != updated.Name || renamed.Organisation.ID != org.ID || renamed.EventID != first.EventID {
		t.Fatal(renamed)
	}
	stop := errors.New("destination closed")
	calls := 0
	err = s.ExportProjectAudit(context.Background(), 1, true, func(audit.ExportEvent) error { calls++; return stop })
	if !errors.Is(err, stop) || calls != 1 || len(read(3, true)) != 0 {
		t.Fatal(err, calls)
	}
}
