package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestLocalIdentityAndMembership(t *testing.T) {
	ctx := context.Background()
	s := auditTestStorage(t, 78)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.BootstrapAdmin(ctx, "operator", "initial test password"))
	must(s.BootstrapAdmin(ctx, "operator", "different test password"))
	admin, err := s.AuthenticateUser(ctx, "operator", "initial test password")
	must(err)
	if admin.Role != "admin" || admin.PasswordHash != "" {
		t.Fatal("incorrect administrator identity")
	}
	if _, err = s.AuthenticateUser(ctx, "operator", "different test password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("bootstrap overwrote existing credentials")
	}
	password := strings.Repeat("p", 72)
	reader, err := s.CreateUser(ctx, "reader", password, "user")
	must(err)
	if _, err = s.AuthenticateUser(ctx, reader.Username, password+"x"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("overlong password accepted")
	}
	if _, err = s.AuthenticateUser(ctx, reader.Username, password); err != nil {
		t.Fatal(err)
	}
	if err = s.BootstrapAdmin(ctx, reader.Username, password); err == nil {
		t.Fatal("regular account promoted during bootstrap")
	}
	if _, err = s.CreateUser(ctx, reader.Username, password, "admin"); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if _, err = s.AuthenticateUser(ctx, "missing", password); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal(err)
	}
	list, err := s.ListUsers(ctx)
	must(err)
	data, err := json.Marshal(list)
	must(err)
	if len(list) != 2 || strings.Contains(string(data), "password") || strings.Contains(string(data), "$2") {
		t.Fatal("unexpected user directory")
	}
	listProjects := func(count int) {
		t.Helper()
		projects, err := s.GetProjectsForUser(ctx, reader.ID)
		if err != nil || projects == nil || len(projects) != count {
			t.Fatalf("listed %v projects, want %d: %v", projects, count, err)
		}
	}
	listProjects(0)
	own, err := s.CreateProjectForUser(ctx, models.Project{Name: "owned"}, reader.ID)
	must(err)
	listProjects(1)
	if allowed, err := s.HasProjectAccess(ctx, reader.ID, own.ID); err != nil || !allowed {
		t.Fatal("owner denied", err)
	}
	must(s.AddProjectMember(ctx, 1, reader.ID))
	must(s.AddProjectMember(ctx, 1, reader.ID))
	listProjects(2)
	if n, err := s.RemoveProjectMember(ctx, 1, reader.ID); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	listProjects(1)
	if allowed, err := s.HasProjectAccess(ctx, reader.ID, 1); err != nil || allowed {
		t.Fatal("revoked membership still active", err)
	}
	if err = s.AddProjectMember(ctx, 1, 999999); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = s.CreateProjectForUser(ctx, models.Project{Name: "rollback"}, 999999); err == nil {
		t.Fatal("invalid membership accepted")
	}
	var count int
	must(s.db.Get(&count, "SELECT count(*) FROM projects WHERE name='rollback'"))
	if count != 0 {
		t.Fatal("project escaped rolled back ownership transaction")
	}
}
