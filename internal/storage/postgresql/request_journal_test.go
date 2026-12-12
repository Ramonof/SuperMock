package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/jmoiron/sqlx"
)

func journalTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TEMP TABLE rest_request_logs(
		id serial, project_id int, stub_id int, method text, path text, status int,
		matched boolean, near_misses jsonb, validation_issues jsonb, graphql_capture bytea, created_at timestamptz default now())`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestGraphQLRecordingStaysWithJournalEntry(t *testing.T) {
	s := Storage{db: journalTestDB(t)}
	ctx := context.Background()
	entry := models.RestRequestLog{ProjectID: 5, Method: "POST", Path: "/graphql", Status: 200}
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	entry.GraphQLCapture = &models.GraphQLCapture{Query: "{hello}", Body: []byte("recorded")}
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	logs, err := s.FindRestRequests(ctx, "5", models.RequestLogFilter{}, 10)
	if err != nil || len(logs) != 2 || !logs[0].Convertible || logs[1].Convertible || logs[0].GraphQLCapture != nil {
		t.Fatal(logs, err)
	}
	id := logs[0].ID
	_, call, err := s.ReadGraphQLCapture(ctx, 5, id)
	if err != nil || call == nil || string(call.Body) != "recorded" {
		t.Fatal(call, err)
	}
	if _, _, err := s.ReadGraphQLCapture(ctx, 6, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("cross-project capture", err)
	}
	if ok, err := s.DeleteRestRequest(ctx, 5, id); err != nil || !ok {
		t.Fatal(err)
	}
	if _, _, err := s.ReadGraphQLCapture(ctx, 5, id); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("capture survived deletion", err)
	}
}

func TestJournalOrdersByInstantAcrossClockChange(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`SET TIME ZONE 'America/New_York';
		INSERT INTO rest_request_logs(project_id,method,path,status,matched,created_at) VALUES
		(1,'GET','/later',200,true,'2024-11-03 06:10:00+00'),
		(1,'GET','/earlier',200,true,'2024-11-03 05:50:00+00')`)
	if err != nil {
		t.Fatal(err)
	}
	store := Storage{db: db}
	logs, err := store.FindRestRequests(context.Background(), "1", models.RequestLogFilter{}, 1)
	if err != nil || len(logs) != 1 || logs[0].Path != "/later" {
		t.Fatalf("newest journal row = %+v, error = %v", logs, err)
	}
}

func TestJournalFiltersBeforeLimitAndScopesCountToProject(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched) VALUES
		(1,'GET','/same',404,false),(1,'GET','/same',404,false),(2,'GET','/same',404,false),
		(1,'POST','/same',404,false),(1,'GET','/other',404,false),(1,'GET','/same',200,true)`)
	if err != nil {
		t.Fatal(err)
	}
	store := Storage{db: db}
	matched := false
	filter := models.RequestLogFilter{Method: "GET", Path: "/same", Status: 404, Matched: &matched}
	ctx := context.Background()
	logs, err := store.FindRestRequests(ctx, "1", filter, 1)
	if err != nil || len(logs) != 1 || logs[0].ID != 2 {
		t.Fatalf("limited matching rows = %+v, err = %v", logs, err)
	}
	count, err := store.CountRestRequests(ctx, "1", filter)
	if err != nil || count != 2 {
		t.Fatalf("count = %d, err = %v", count, err)
	}
	filter.Path = "/missing"
	logs, err = store.FindRestRequests(ctx, "1", filter, 1)
	if err != nil || logs == nil || len(logs) != 0 {
		t.Fatalf("empty collection = %#v, err = %v", logs, err)
	}
	for _, check := range []struct {
		project int
		want    bool
	}{{2, false}, {1, true}, {1, false}} {
		deleted, err := store.DeleteRestRequest(ctx, check.project, 2)
		if err != nil || deleted != check.want {
			t.Fatalf("delete in project %d: %v, %v", check.project, deleted, err)
		}
	}
	for project, want := range map[string]int64{"1": 4, "2": 1} {
		count, err := store.CountRestRequests(ctx, project, models.RequestLogFilter{})
		if err != nil || count != want {
			t.Fatalf("project %s: %d, %v", project, count, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched)
		SELECT 1,'GET','/same',404,false FROM generate_series(1,501);
		INSERT INTO rest_request_logs(project_id,method,path,status,matched) VALUES (1,'GET','/same',503,false)`); err != nil {
		t.Fatal(err)
	}
	filter.Path = "/same"
	if n, err := store.DeleteFilteredRestRequests(ctx, "1", models.RequestLogFilter{}); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	for _, want := range []int64{502, 0} {
		if n, err := store.DeleteFilteredRestRequests(ctx, "1", filter); err != nil || n != want {
			t.Fatalf("deleted %d, want %d, err=%v", n, want, err)
		}
	}
	for project, want := range map[string]int64{"1": 4, "2": 1} {
		if n, err := store.CountRestRequests(ctx, project, models.RequestLogFilter{}); err != nil || n != want {
			t.Fatal(project, n, err)
		}
	}
}
