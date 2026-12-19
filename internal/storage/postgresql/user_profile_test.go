package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestUserProfileIsSeparateFromCredentialsAndDirectory(t *testing.T) {
	s := auditTestStorage(t, 84)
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
	p, err = s.UpdateUserProfile(ctx, user.ID, "test@example.org", true)
	if err != nil || p.User != user || p.EmailAddress != "test@example.org" || !p.MarketingOptIn {
		t.Fatal(p, err)
	}
	if got, err := s.UserProfile(ctx, user.ID); err != nil || got != p {
		t.Fatal(got, err)
	}
	if _, err := s.UpdateUserProfile(ctx, user.ID, "", true); err == nil {
		t.Fatal("opt-in without email")
	}
	if _, err := s.UpdateUserProfile(ctx, -1, "", false); !errors.Is(err, sql.ErrNoRows) {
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
