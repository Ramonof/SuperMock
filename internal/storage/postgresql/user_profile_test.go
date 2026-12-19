package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestUserProfileIsSeparateFromCredentialsAndDirectory(t *testing.T) {
	s := auditTestStorage(t, 98)
	ctx := context.Background()
	const password = "local profile test"
	user, err := s.CreateUser(ctx, "profile", password, "user")
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.UserProfile(ctx, user.ID)
	if err != nil || p.EmailAddress != "" || p.MarketingOptIn {
		t.Fatal(p, err)
	}
	p, err = s.UpdateUserProfile(ctx, user.ID, "test@example.org", true, nil)
	if err != nil || p.User != user || p.EmailAddress != "test@example.org" || !p.MarketingOptIn {
		t.Fatal(p, err)
	}
	if got, err := s.UserProfile(ctx, user.ID); err != nil || got != p {
		t.Fatal(got, err)
	}
	if _, err := s.UpdateUserProfile(ctx, user.ID, "", true, nil); err == nil {
		t.Fatal("opt-in without email")
	}
	if _, err := s.UpdateUserProfile(ctx, -1, "", false, nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if got, err := s.AuthenticateUser(ctx, user.Username, password); err != nil || got != user {
		t.Fatal("login changed", err)
	}
	list, err := s.ListUsers(ctx)
	if err != nil || len(list) != 1 || list[0] != user {
		t.Fatal(list, err)
	}
}

func TestOrganisationMembersFilterUsesOnlySharedEmail(t *testing.T) {
	s := auditTestStorage(t, 98)
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "alice", "local test password", "user")
	if err != nil {
		t.Fatal(err)
	}
	share := true
	update := func(address string, optIn bool, visibility *bool) {
		t.Helper()
		if _, err := s.UpdateUserProfile(ctx, u.ID, address, optIn, visibility); err != nil {
			t.Fatal(err)
		}
	}
	search := func(q string, offset, total int, email string) {
		t.Helper()
		got, n, err := s.OrganisationMembers(ctx, q, 1, offset)
		if err != nil || n != total || len(got) != max(0, total-offset) || len(got) > 0 && (got[0].Email != email || got[0].Username != "alice") {
			t.Fatal(q, got, n, err)
		}
	}
	const email = "a%z@example.org"
	update(email, true, nil)
	search("@example", 0, 0, "")
	search("ALICE", 0, 1, "")
	update(email, false, &share)
	search("%Z@EX", 0, 1, email)
	search("_", 0, 0, "")
	search("alice", 1, 1, "")
	update(email, true, nil)
	search("alice", 0, 1, email)
	update("new@example.org", true, nil)
	search("@example", 0, 0, "")
	update(email, false, &share)
	share = false
	update(email, false, &share)
	search("@example", 0, 0, "")
}
