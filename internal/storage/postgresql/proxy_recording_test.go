package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestProxySessionsBelongToProjectAndRejectStaleStops(t *testing.T) {
	s := Storage{db: journalTestDB(t)}
	_, err := s.db.Exec("CREATE TEMP TABLE project_proxy_recording(project_id int PRIMARY KEY,session_id bigserial UNIQUE,target text NOT NULL,duplicate_policy text NOT NULL,transformation_rules text NOT NULL,wire_options text NOT NULL DEFAULT '')")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := s.StartProxyRecording(ctx, 1, "http://upstream.test/a", "", "")
	if err != nil || first.ID == 0 {
		t.Fatal(first, err)
	}
	if _, err := s.StartProxyRecording(ctx, 1, "http://upstream.test/b", "", ""); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	other, err := s.StartProxyRecording(ctx, 2, "http://upstream.test/b", "", "")
	if err != nil || other.ID == first.ID {
		t.Fatal(other, err)
	}
	if err := s.StopProxyRecording(ctx, 1, other.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if found, err := s.ProxyRecording(ctx, 1); err != nil || found != first {
		t.Fatal(found, err)
	}
	if err := s.StopProxyRecording(ctx, 1, first.ID); err != nil {
		t.Fatal(err)
	}
	if found, err := s.ProxyRecording(ctx, 1); err != nil || found.ID != 0 {
		t.Fatal(found, err)
	}
	next, err := s.StartProxyRecording(ctx, 1, "http://upstream.test/new", "", "")
	if err != nil || next.ID == first.ID {
		t.Fatal(next, err)
	}
	if err := s.StopProxyRecording(ctx, 1, first.ID); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if found, err := s.ProxyRecording(ctx, 2); err != nil || found != other {
		t.Fatal(found, err)
	}
}

func TestProxyPolicyRejectsLateResults(t *testing.T) {
	s := auditTestStorage(t, 114)
	ctx := context.Background()
	if _, err := s.StartProxyRecording(ctx, 1, "http://example.org", "invalid", ""); err == nil {
		t.Fatal("invalid policy")
	}
	session, err := s.StartProxyRecording(ctx, 1, "http://example.org", "overwrite", `[{"template":{"request":{"method":"POST"}}}]`)
	if err != nil || session.DuplicatePolicy != "overwrite" || session.TransformationRules == "" {
		t.Fatal(session, err)
	}
	if found, err := s.ProxyRecording(ctx, 1); err != nil || found != session {
		t.Fatal(found, err)
	}
	calls := 0
	plan := func(rows []models.RestStub) ([]models.RestStub, error) { calls++; return nil, nil }
	if _, err := s.ApplyProxyMappings(ctx, 1, session, plan); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	if err := s.StopProxyRecording(ctx, 1, session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.StartProxyRecording(ctx, 1, session.Target, session.DuplicatePolicy, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyProxyMappings(ctx, 1, session, plan); !errors.Is(err, storage.ErrConflict) || calls != 1 {
		t.Fatal(err, calls)
	}
}
