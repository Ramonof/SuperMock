package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestApplyRecordedMappingsTransaction(t *testing.T) {
	s := auditTestStorage(t, 110)
	ctx := audit.WithActor(context.Background(), "recorder")
	first := models.RestStub{ProjectId: 1, Name: "one", Path: "/one", Method: "GET", Type: "text", ResponseStatus: 200, ResponseBody: "original", QueryParams: "{}", ResponseSequence: "[]"}
	other := first
	other.Name, other.Path = "other", "/other"
	if err := s.SaveStubs(ctx, []models.RestStub{first, other}); err != nil {
		t.Fatal(err)
	}
	read := func() []models.RestStub {
		t.Helper()
		rows, err := s.Stubs(ctx, "1")
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	before := read()
	var originalID, otherID int
	for _, row := range before {
		if row.Name == "one" {
			originalID = row.ID
		} else {
			otherID = row.ID
		}
	}
	plan := func(rows []models.RestStub) ([]models.RestStub, error) {
		if len(rows) != 2 || rows[0].ID != originalID {
			t.Fatalf("unexpected snapshot %v", rows)
		}
		updated := rows[0]
		updated.ResponseBody = "updated"
		added := first
		added.Name = "capture"
		return []models.RestStub{updated, added}, nil
	}
	if n, err := s.ApplyRecordedMappings(ctx, 1, plan); n != 0 || !errors.Is(err, storage.ErrConflict) {
		t.Fatal(n, err)
	}
	if got := read(); len(got) != 2 || got[0].ResponseBody != "original" || got[1].ResponseBody != "original" {
		t.Fatal(got)
	}
	n, err := s.ApplyRecordedMappings(ctx, 1, func(rows []models.RestStub) ([]models.RestStub, error) {
		delta, _ := plan(rows)
		priority := int32(6)
		delta[0].Priority = &priority
		return delta, nil
	})
	if n != 2 || err != nil {
		t.Fatal(n, err)
	}
	got := read()
	if len(got) != 3 {
		t.Fatal(got)
	}
	for _, row := range got {
		switch row.Name {
		case "one":
			if row.ID != originalID || row.ResponseBody != "updated" || row.EffectivePriority() != 6 {
				t.Fatal(row)
			}
		case "other":
			if row.ID != otherID || row.ResponseBody != "original" {
				t.Fatal(row)
			}
		case "capture":
			if row.ID == originalID || row.EffectivePriority() != 5 {
				t.Fatal(row)
			}
		default:
			t.Fatal(row)
		}
	}
	events, err := s.ProjectAuditEvents(ctx, 1, 0, 50, false)
	if err != nil || len(events) != 4 || events[0].Actor == nil || *events[0].Actor != "recorder" {
		t.Fatal(events, err)
	}
	enabled := true
	if err := s.PutOpenAPIContract(ctx, 1, models.OpenAPIContract{Document: "{}", Mode: "soft"}, nil, models.OpenAPIStubGeneration{GenerateDocument: &enabled}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyRecordedMappings(ctx, 1, plan); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
}

func TestWireRecordingRejectsStaleCapturesAndRollsBack(t *testing.T) {
	s := auditTestStorage(t, 116)
	entry := models.RestRequestLog{Method: "GET", Path: "/test", Status: 200}
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	start := func() int64 {
		must(s.StartWireRecording(ctx, 1, "https://target.invalid", "{}"))
		session, err := s.ProxyRecording(ctx, 1)
		must(err)
		return session.ID
	}
	id := start()
	must(s.StageWireCapture(ctx, 1, id, []byte("first"), entry, nil))
	must(s.StageWireCapture(ctx, 1, id, []byte("second"), entry, nil))
	abort := errors.New("reject plan")
	plan := func(_ []models.RestStub, raw []json.RawMessage) ([]models.RestStub, error) {
		if len(raw) != 2 || string(raw[0]) != "first" || string(raw[1]) != "second" {
			t.Fatal(raw)
		}
		return nil, abort
	}
	if err := s.FinishWireRecording(ctx, 1, id, true, plan); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	abort = nil
	must(s.FinishWireRecording(ctx, 1, id, false, plan))
	next := start()
	if err := s.StageWireCapture(ctx, 1, id, []byte("late"), entry, nil); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.FinishWireRecording(ctx, 1, id, true, plan); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err := s.StageWireCapture(ctx, 2, next, []byte("other"), entry, nil); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	_, err := s.db.Exec("INSERT INTO wire_recording_captures(session_id,mapping) SELECT $1,'{}' FROM generate_series(1,1000)", next)
	must(err)
	if err := s.StageWireCapture(ctx, 1, next, []byte("too many"), entry, nil); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	must(s.StopProxyRecording(ctx, 1, next))
	var rows int
	must(s.db.Get(&rows, "SELECT count(*) FROM wire_recording_captures"))
	if rows != 0 {
		t.Fatal(rows)
	}
}

func TestWireRecordingLocksProjectBeforeSession(t *testing.T) {
	s := auditTestStorage(t, 116)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.StartWireRecording(ctx, 1, "https://example.org", "{}"))
	session, err := s.ProxyRecording(ctx, 1)
	must(err)
	var schema string
	must(s.db.GetContext(ctx, &schema, "SELECT current_schema()"))
	db, err := sqlx.ConnectContext(ctx, "postgres", os.Getenv("SUPERMOCK_TEST_DATABASE_URL"))
	must(err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.ExecContext(ctx, "SET search_path TO "+pq.QuoteIdentifier(schema))
	must(err)
	var pid int
	must(db.GetContext(ctx, &pid, "SELECT pg_backend_pid()"))
	// Reproduce stop holding the parent while an upstream reply arrives.
	tx, err := s.db.BeginTxx(ctx, nil)
	must(err)
	defer tx.Rollback()
	must(lockProjectForWireChange(ctx, tx, 1))
	result := make(chan error, 1)
	go func() {
		worker := Storage{db: db}
		result <- worker.StageWireCapture(ctx, 1, session.ID, []byte("{}"), models.RestRequestLog{Method: "GET", Path: "/test", Status: 200}, nil)
	}()
	for {
		var blocked bool
		must(tx.GetContext(ctx, &blocked, "SELECT pg_backend_pid()=ANY(pg_blocking_pids($1))", pid))
		if blocked {
			break
		}
		select {
		case err := <-result:
			t.Fatalf("append bypassed project lock: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
	// Stop must be able to take the session lock without waiting for append.
	var active int64
	must(tx.GetContext(ctx, &active, "SELECT session_id FROM project_proxy_recording WHERE project_id=1 FOR UPDATE NOWAIT"))
	_, err = tx.ExecContext(ctx, "DELETE FROM project_proxy_recording WHERE session_id=$1", active)
	must(err)
	must(tx.Commit())
	if err := <-result; !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	var count int
	must(s.db.GetContext(ctx, &count, "SELECT count(*) FROM rest_request_logs"))
	if count != 0 {
		t.Fatal("journal entry leaked after stop", count)
	}
}

func TestWireRecordingSessionSnapshotIsolation(t *testing.T) {
	s := auditTestStorage(t, 116)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const options = `{"persist":false}`
	start := func() int64 {
		must(s.StartWireRecording(ctx, 1, "https://target.invalid", options))
		active, err := s.ProxyRecording(ctx, 1)
		must(err)
		return active.ID
	}
	id := start()
	entry := models.RestRequestLog{Method: "GET", Path: "/a", Status: 200}
	for _, value := range []string{"one", "two"} {
		must(s.StageWireCapture(ctx, 1, id, []byte(value), entry, nil))
	}
	var results []string
	collect := func(_ models.WireJournalEntry, data []byte) error {
		results = append(results, string(data))
		return nil
	}
	if _, err := s.VisitRecordingEvents(ctx, 2, true, nil, id, collect); !errors.Is(err, storage.ErrConflict) || len(results) != 0 {
		t.Fatal(results, err)
	}
	abort := errors.New("stop reading")
	if _, err := s.VisitRecordingEvents(ctx, 1, true, nil, id, func(_ models.WireJournalEntry, _ []byte) error { return abort }); !errors.Is(err, abort) {
		t.Fatal(err)
	}
	var all []string
	must(s.db.SelectContext(ctx, &all, "SELECT request_uuid::text FROM rest_request_logs WHERE project_id=1 ORDER BY id"))
	if len(all) != 2 {
		t.Fatal(all)
	}
	raw, err := s.VisitRecordingEvents(ctx, 1, false, all[1:], id, collect)
	must(err)
	if raw != options || len(results) != 1 || results[0] != "two" {
		t.Fatal(raw, results)
	}
	must(s.StopProxyRecording(ctx, 1, id))
	next := start()
	if _, err := s.VisitRecordingEvents(ctx, 1, false, nil, id, collect); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	raw, err = s.VisitRecordingEvents(ctx, 1, false, nil, next, collect)
	must(err)
	if raw != options || len(results) != 1 {
		t.Fatal(raw, results)
	}
}
