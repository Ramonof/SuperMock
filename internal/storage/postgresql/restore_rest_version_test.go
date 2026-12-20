package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestRestoreVersionAsset(t *testing.T) {
	s := auditTestStorage(t, 106)
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	head := func() int64 {
		t.Helper()
		var value int64
		if err := s.db.Get(&value, "SELECT max(id) FROM project_versions WHERE project_id=1"); err != nil {
			t.Fatal(err)
		}
		return value
	}
	state := func() string {
		t.Helper()
		var value string
		if err := s.db.Get(&value, "SELECT COALESCE((SELECT (to_jsonb(s)-'response_sequence_index')::text FROM reststubs s WHERE project_id=1 AND id=1),'absent')"); err != nil {
			t.Fatal(err)
		}
		return value
	}
	run(`INSERT INTO reststubs(project_id,name,path,method,response_status,response_headers,priority,response_body,created_at)
		VALUES(1,'Welcome','/a','GET',201,'{"X-Test":"yes"}',7,'one','2026-01-07T09:00:00Z')`)
	first, original := head(), state()
	run("UPDATE reststubs SET response_body='two',response_status=202,priority=3,response_sequence_index=4 WHERE id=1")
	second, edited := head(), state()
	restore := func(version, expected int64, side, compare string, want error) int64 {
		t.Helper()
		v, err := s.RestoreVersionAsset(ctx, 1, version, models.VersionRestore{Head: expected, Asset: "rest_stub", Key: "1", Side: side, Compare: compare})
		if !errors.Is(err, want) {
			t.Fatalf("restore got %v, want %v", err, want)
		}
		return v
	}
	restore(second, first, "before", "", storage.ErrConflict)
	if state() != edited || head() != second {
		t.Fatal("conflict changed project")
	}
	third := restore(first, second, "before", "latest", nil)
	if state() != original || third <= second || third != head() {
		t.Fatal("comparison did not restore original state")
	}
	var counter int
	if err := s.db.Get(&counter, "SELECT response_sequence_index FROM reststubs WHERE id=1"); err != nil || counter != 4 {
		t.Fatal(counter, err)
	}
	if v := restore(first, third, "after", "", nil); v != third {
		t.Fatal("no-op created history", v)
	}
	restore(first, third, "before", "", nil)
	if state() != "absent" {
		t.Fatal("undo creation retained stub")
	}
	restore(second, head(), "after", "", nil)
	if state() != edited {
		t.Fatal("failed to recreate original ID and fields")
	}
	run("DELETE FROM reststubs WHERE id=1")
	deleted := head()
	run("INSERT INTO reststubs(project_id,name,path,method) VALUES(1,'Other','/a','GET')")
	// A route conflicts only when all of its matcher and priority fields match.
	run("UPDATE reststubs SET priority=3 WHERE name='Other'")
	h := head()
	restore(deleted, h, "before", "", storage.ErrConflict)
	if head() != h || state() != "absent" {
		t.Fatal("partially applied conflicting restore")
	}
	run("DELETE FROM reststubs WHERE name='Other'")
	restore(deleted, head(), "before", "", nil)
	if state() != edited {
		t.Fatal("undo deletion did not recreate snapshot")
	}
	run("INSERT INTO projects(name) VALUES('other'); UPDATE reststubs SET project_id=2 WHERE id=1")
	h = head()
	restore(second, h, "after", "", storage.ErrConflict)
	if head() != h || state() != "absent" {
		t.Fatal("restore moved another project's stub")
	}
	if _, err := s.RestoreVersionAsset(ctx, 2, first, models.VersionRestore{Head: h, Asset: "rest_stub", Key: "1", Side: "after"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	restore(first, h, "before", "latest", storage.ErrConflict)
}
