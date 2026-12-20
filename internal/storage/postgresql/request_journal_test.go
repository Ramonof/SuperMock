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
		id serial, request_uuid uuid DEFAULT gen_random_uuid(), recorded_response jsonb, project_id int, stub_id int, method text, path text, status int,
		grpc_code smallint, grpc_reason text, grpc_stub_id int, matched boolean, near_misses jsonb, validation_issues jsonb, graphql_capture bytea, request_body text, binary_body bytea, request_fields jsonb, webhook_trace uuid UNIQUE, webhook_events jsonb, webhook_messages jsonb, created_at timestamptz default now())`)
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

func TestJournalSearchesRecordedValues(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`INSERT INTO rest_request_logs(project_id, method, path, status, matched, near_misses, validation_issues) VALUES
		(1,'GET','/cart/%_A',404,false,'[{"name":"Order lookup","differences":["Wrong \"region\""]}]',NULL),
		(1,'POST','/lookup',422,false,NULL,'[{"httpMessage":"request","rule":"Order total","field":"amount"}]'),
		(1,'POST','/other',200,true,NULL,NULL),
		(2,'GET','/other',200,true,'[{"name":"Order lookup"}]',NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	store := Storage{db: db}
	ctx := context.Background()
	for _, tc := range []struct {
		search, method string
		count, latest  int
	}{
		{"oRdEr", "", 2, 2}, {"order", "GET", 1, 1}, {"%_", "", 1, 1}, {`"region"`, "", 1, 1},
		{"amount", "", 1, 2}, {"httpMessage", "", 0, 0}, {"lookup", "", 2, 2},
		{"22", "", 1, 2}, {"pOsT", "", 2, 3}, {"other", "", 1, 3}, {"' OR true", "", 0, 0},
	} {
		filter := models.RequestLogFilter{Search: tc.search, Method: tc.method}
		n, err := store.CountRestRequests(ctx, "1", filter)
		if err != nil || n != int64(tc.count) {
			t.Fatalf("%q: count %d, %v", tc.search, n, err)
		}
		rows, err := store.FindRestRequests(ctx, "1", filter, 1)
		if err != nil || len(rows) != min(tc.count, 1) || (len(rows) > 0 && rows[0].ID != int64(tc.latest)) {
			t.Fatal(tc, rows, err)
		}
	}
	if n, err := store.DeleteFilteredRestRequests(ctx, "1", models.RequestLogFilter{Search: "Order"}); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	for _, project := range []string{"1", "2"} {
		if n, err := store.CountRestRequests(ctx, project, models.RequestLogFilter{}); err != nil || n != 1 {
			t.Fatal(project, n, err)
		}
	}
}

func TestJournalSearchesStoredBodyWithoutListingIt(t *testing.T) {
	s := Storage{db: journalTestDB(t)}
	ctx := context.Background()
	body := "exact_% Тест"
	entry := models.RestRequestLog{ProjectID: 1, Method: "POST", Path: "/orders", Status: 200, RequestBody: &body}
	if err := s.RecordRestRequest(ctx, entry); err != nil {
		t.Fatal(err)
	}
	rows, err := s.FindRestRequests(ctx, "1", models.RequestLogFilter{BodyContains: "_% Т", Search: "exact"}, 10)
	if err != nil || len(rows) != 1 || !rows[0].HasRequestBody || rows[0].RequestBody != nil {
		t.Fatal(rows, err)
	}
	detail, err := s.GetRestRequest(ctx, 1, rows[0].ID)
	if err != nil || detail == nil || detail.RequestBody == nil || *detail.RequestBody != body {
		t.Fatal(detail, err)
	}
	for _, tc := range []struct{ project, needle string }{{"2", "exact"}, {"1", "EXACT"}, {"1", "xt"}} {
		n, err := s.DeleteFilteredRestRequests(ctx, tc.project, models.RequestLogFilter{BodyContains: tc.needle})
		if err != nil || n != 0 {
			t.Fatal(tc, n, err)
		}
	}
	n, err := s.DeleteFilteredRestRequests(ctx, "1", models.RequestLogFilter{BodyContains: body})
	if err != nil || n != 1 {
		t.Fatal(n, err)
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
