package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestEffectiveProjectRoles(t *testing.T) {
	s := auditTestStorage(t, 78)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES
		('alice','','user'),('bob','','user'),('root','','admin');
		INSERT INTO role_models(project_id,user_id,role) VALUES(1,1,'user')`)
	must(err)
	migrate := func(direction string) {
		t.Helper()
		data, err := os.ReadFile("../../../migrations/79_project_roles." + direction + ".sql")
		must(err)
		_, err = s.db.Exec(string(data))
		must(err)
	}
	migrate("up")
	check := func(user int, want string) {
		t.Helper()
		role, err := s.ProjectRole(ctx, user, 1)
		must(err)
		list, err := s.GetProjectsForUser(ctx, user)
		must(err)
		if role != want || len(list) > 1 || (len(list) == 0) != (want == "") {
			t.Fatalf("user %d got %q list %v, want %q", user, role, list, want)
		}
	}
	check(1, "write")
	check(2, "")
	team, err := s.SaveTeam(ctx, 0, "QA")
	must(err)
	must(s.SetTeamMember(ctx, team.ID, 1, true))
	must(s.SetProjectRole(ctx, 1, "team", team.ID, "admin"))
	must(s.SetProjectRole(ctx, 1, "workspace", 0, "read"))
	check(1, "admin")
	check(2, "read")
	must(s.SetTeamMember(ctx, team.ID, 1, false))
	check(1, "write")
	must(s.SetProjectRole(ctx, 1, "user", 1, "read"))
	must(s.AddProjectMember(ctx, 1, 1))
	check(1, "read")
	must(s.SetTeamMember(ctx, team.ID, 2, true))
	check(2, "admin")
	must(s.DeleteTeam(ctx, team.ID))
	check(2, "read")
	must(s.SetProjectRole(ctx, 1, "workspace", 0, ""))
	check(2, "")
	visible, err := s.ProjectSubjects(ctx, 1, false)
	must(err)
	if len(visible) != 1 || visible[0].Name != "alice" || visible[0].Role != "read" {
		t.Fatal(visible)
	}
	all, err := s.ProjectSubjects(ctx, 1, true)
	must(err)
	if len(all) != 3 {
		t.Fatal(all)
	}
	for _, id := range []int{3, 99} {
		if err := s.SetProjectRole(ctx, 1, "user", id, "write"); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("invalid recipient", id, err)
		}
	}
	if _, err := s.ProjectSubjects(ctx, 99, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	p, err := s.CreateProjectForUser(ctx, models.Project{Name: "owned"}, 2)
	must(err)
	role, err := s.ProjectRole(ctx, 2, p.ID)
	must(err)
	if role != "admin" {
		t.Fatal(role)
	}
	migrate("down")
	var count int
	must(s.db.Get(&count, "SELECT count(*) FROM role_models WHERE user_id=1"))
	if count != 0 {
		t.Fatal("read-only grant elevated on downgrade")
	}
	must(s.db.Get(&role, "SELECT role FROM role_models WHERE user_id=2"))
	if role != "user" {
		t.Fatal(role)
	}
}
