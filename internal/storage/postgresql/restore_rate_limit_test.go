package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestRestoreVersionedRateLimit(t *testing.T) {
	s := auditTestStorage(t, 51)
	ctx := context.Background()
	run := func(q string) {
		t.Helper()
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	head := func() int64 {
		t.Helper()
		h, err := s.ProjectVersions(ctx, 1, 0, 1)
		if err != nil || len(h) != 1 {
			t.Fatal(h, err)
		}
		return h[0].ID
	}
	take := func() int {
		t.Helper()
		var retry int
		if err := s.db.Get(&retry, "SELECT take_rest_rate_limit(1,'daily')"); err != nil {
			t.Fatal(err)
		}
		return retry
	}
	run("INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst,is_default) VALUES(1,'daily',1,'days',0,true)")
	first := head()
	restore := func(side string, want error) {
		t.Helper()
		_, err := s.RestoreVersionAsset(ctx, 1, first, models.VersionRestore{Head: head(), Asset: "rate_limit", Key: "daily", Side: side})
		if !errors.Is(err, want) {
			t.Fatalf("restore %s: got %v, want %v", side, err, want)
		}
	}
	if take() != 0 || take() <= 0 {
		t.Fatal("initial allowance")
	}
	restore("after", nil)
	if head() != first || take() <= 0 {
		t.Fatal("no-op restore refilled bucket")
	}
	run("UPDATE rest_rate_limits SET burst=3 WHERE name='daily'")
	restore("after", nil)
	if take() != 0 || take() <= 0 {
		t.Fatal("restored burst not in use")
	}
	run("INSERT INTO reststubs(name,project_id,path,method,rate_limit_name) VALUES('stock',1,'/stock','GET','daily')")
	beforeConflict := head()
	restore("before", storage.ErrConflict)
	var bound string
	if err := s.db.Get(&bound, "SELECT rate_limit_name FROM reststubs WHERE name='stock'"); err != nil || bound != "daily" || head() != beforeConflict {
		t.Fatal(bound, err)
	}
	run("UPDATE reststubs SET rate_limit_name=NULL WHERE name='stock'")
	restore("before", nil)
	current, err := s.RateLimits(ctx, 1)
	if err != nil || len(current.Limits) != 0 {
		t.Fatal(current, err)
	}
	run("INSERT INTO rest_rate_limits(project_id,name,rate,unit,burst,is_default) VALUES(1,'other',1,'seconds',0,true)")
	beforeConflict = head()
	restore("after", storage.ErrConflict)
	if head() != beforeConflict {
		t.Fatal("default conflict changed history")
	}
	run("UPDATE rest_rate_limits SET is_default=false WHERE name='other'")
	restore("after", nil)
	current, err = s.RateLimits(ctx, 1)
	if err != nil || len(current.Limits) != 2 || current.Default != "daily" || current.Limits["daily"].Unit != "days" {
		t.Fatal(current, err)
	}
}
