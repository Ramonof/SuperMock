package postgresql

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"testing"
)

func TestGitKeyAccess(t *testing.T) {
	s := auditTestStorage(t, 82)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES ('editor','','user'),('other','','user');
        INSERT INTO teams(name) VALUES('QA');INSERT INTO team_members VALUES(1,1);`); err != nil {
		t.Fatal(err)
	}
	key, err := s.CreateGitKey(ctx, "Visible", "git@example.org:team/api.git")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateGitKey(ctx, "Hidden", key.Repository); err != nil {
		t.Fatal(err)
	}
	check := func(user int, allowed bool) {
		t.Helper()
		granted, e := s.CanUseGitKey(ctx, key.ID, user)
		if e != nil || granted != allowed {
			t.Fatal("access", user, granted, e)
		}
		keys, total, e := s.GitKeys(ctx, user, false, "", 20, 0)
		if e != nil || len(keys) != total || (allowed && (total != 1 || keys[0] != key)) || (!allowed && total != 0) {
			t.Fatal(keys, total, e)
		}
	}
	check(1, false)
	change := func(kind string, grant bool) {
		t.Helper()
		if err := s.SetGitKeyAccess(ctx, key.ID, kind, 1, grant); err != nil {
			t.Fatal(err)
		}
	}
	change("user", true)
	change("user", true)
	check(1, true)
	change("team", true)
	check(1, true)
	check(2, false)
	subjects, err := s.GitKeySubjects(ctx, key.ID)
	if err != nil || len(subjects) != 3 || subjects[0].Kind != "team" || subjects[0].Role != "use" || subjects[1].Role != "use" || subjects[2].Role != "" {
		t.Fatal(subjects, err)
	}
	change("user", false)
	check(1, true)
	if _, err = s.db.Exec("DELETE FROM team_members"); err != nil {
		t.Fatal(err)
	}
	check(1, false)
	if err = s.SetGitKeyAccess(ctx, key.ID, "team", 999, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.DeleteGitKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.GitKeySubjects(ctx, key.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var count int
	if err = s.db.Get(&count, "SELECT count(*) FROM git_key_access"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
