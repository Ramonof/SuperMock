package postgresql

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
)

func seedWireJournal(t *testing.T) (*Storage, string, string) {
	t.Helper()
	s := auditTestStorage(t, 116)
	if _, err := s.db.Exec(`INSERT INTO projects(name) VALUES ('second');
 INSERT INTO rest_request_logs(project_id,method,path,status,matched,grpc_code,request_fields,request_body) VALUES
 (1,'POST','/hit',201,true,NULL,'{"headers":{"X-Trace":["one"]},"url":"/hit?x=42"}','captured'),
 (1,'POST','/miss',404,false,NULL,NULL,NULL),
 (1,'POST','/rpc',200,false,12,NULL,NULL),
 (2,'POST','/other',200,true,NULL,NULL,NULL)`); err != nil {
		t.Fatal(err)
	}
	var httpID, grpcID string
	if err := s.db.QueryRow("SELECT a.request_uuid,b.request_uuid FROM rest_request_logs a,rest_request_logs b WHERE a.path='/hit' AND b.path='/rpc'").Scan(&httpID, &grpcID); err != nil {
		t.Fatal(err)
	}
	return s, httpID, grpcID
}

func TestWireJournalClockRollbackAndTies(t *testing.T) {
	s := Storage{db: journalTestDB(t)}
	_, err := s.db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched,created_at) VALUES
 (1,'GET','/first',200,true,'2025-01-01 00:00:02+00'),
 (1,'GET','/tie',200,true,'2025-01-01 00:00:02+00'),
 (1,'GET','/clock-stepped-back',200,true,'2025-01-01 00:00:01+00')`)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var paths []string
	visit := func(row models.WireJournalEntry) error { paths = append(paths, row.Path); return nil }
	since := time.Date(2025, 1, 1, 0, 0, 1, 0, time.UTC)
	total, err := s.ListWireRequests(ctx, "1", &since, 1, visit)
	if err != nil || total != 2 || !slices.Equal(paths, []string{"/tie"}) {
		t.Fatalf("page %v total %d err %v", paths, total, err)
	}
	paths = nil
	if err := s.FindWireRequests(ctx, "1", models.RequestLogFilter{}, visit); err != nil || !slices.Equal(paths, []string{"/tie", "/first", "/clock-stepped-back"}) {
		t.Fatalf("find %v err %v", paths, err)
	}
}

func TestWireJournalLookup(t *testing.T) {
	s, id, rpc := seedWireJournal(t)
	ctx := context.Background()
	for project, key := range map[string]string{"1": rpc, "2": id} {
		if row, err := s.GetWireRequest(ctx, project, key); err != nil || row != nil {
			t.Fatal(row, err)
		}
	}
	row, err := s.GetWireRequest(ctx, "1", id)
	if err != nil || row == nil || row.UUID != id || row.Status != 201 || !row.Matched || row.RequestFields.URL != "/hit?x=42" || *row.RequestBody != "captured" {
		t.Fatal(row, err)
	}
	total, err := s.ListWireRequests(ctx, "1", nil, 1, func(entry models.WireJournalEntry) error {
		if entry.Path != "/miss" {
			t.Fatal(entry)
		}
		return nil
	})
	if err != nil || total != 2 {
		t.Fatal(total, err)
	}
}

func TestWireJournalDelete(t *testing.T) {
	s, id, rpc := seedWireJournal(t)
	ctx := context.Background()
	for _, tc := range []struct {
		project, key string
		want         bool
	}{
		{"2", id, false}, {"1", rpc, false}, {"1", id, true}, {"1", id, false},
	} {
		if ok, err := s.DeleteWireRequest(ctx, tc.project, tc.key); err != nil || ok != tc.want {
			t.Fatal(tc, ok, err)
		}
	}
	var n int
	if err := s.db.Get(&n, "SELECT count(*) FROM rest_request_logs"); err != nil || n != 3 {
		t.Fatal(n, err)
	}
}

func TestWireJournalFind(t *testing.T) {
	s, id, _ := seedWireJournal(t)
	ctx := context.Background()
	for matcher, want := range map[string]int{
		`{"headers":{"X-Trace":{"equalTo":"one"}},"bodyPatterns":[{"contains":"apt"}]}`: 1,
		`{"bodyPatterns":[{"doesNotContain":"other"}]}`:                                 1,
		`{"headers":{"X-Trace":{"equalTo":"other"}}}`:                                   0,
		`{"url":{"equalTo":"/hit?x=42"}}`:                                               1,
	} {
		var rules models.RequestConditions
		if err := json.Unmarshal([]byte(matcher), &rules); err != nil {
			t.Fatal(matcher, err)
		}
		filter := models.RequestLogFilter{Rules: &rules, Protocol: "http"}
		n := 0
		err := s.FindWireRequests(ctx, "1", filter, func(row models.WireJournalEntry) error {
			if row.UUID != id || row.RequestBody == nil || *row.RequestBody != "captured" {
				t.Fatal(matcher, row)
			}
			n++
			return nil
		})
		if err != nil || n != want {
			t.Fatal(matcher, n, err)
		}
		if count, err := s.CountRestRequests(ctx, "1", filter); err != nil || count != int64(n) {
			t.Fatal(matcher, count, err)
		}
	}
}

func TestWireJournalAtomicRemoval(t *testing.T) {
	s, _, _ := seedWireJournal(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched)
 SELECT 1,'POST','/batch',200,true FROM generate_series(1,130)`); err != nil {
		t.Fatal(err)
	}
	check := func(want int) {
		t.Helper()
		var n int
		if err := s.db.Get(&n, "SELECT count(*) FROM rest_request_logs"); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	filter := models.RequestLogFilter{Method: "POST"}
	fail := errors.New("failed to prepare response")
	n := 0
	err := s.RemoveWireRequests(ctx, "1", filter, func(row models.WireJournalEntry) error {
		n++
		if n == 129 {
			return fail
		}
		return nil
	})
	if !errors.Is(err, fail) {
		t.Fatal(n, err)
	}
	check(134)
	if _, err := s.db.Exec(`CREATE FUNCTION skip_miss() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF OLD.path='/miss' THEN RETURN NULL; END IF; RETURN OLD; END $$;
 CREATE TRIGGER skip_miss BEFORE DELETE ON rest_request_logs FOR EACH ROW EXECUTE FUNCTION skip_miss()`); err != nil {
		t.Fatal(err)
	}
	visit := func(row models.WireJournalEntry) error { n++; return nil }
	if err := s.RemoveWireRequests(ctx, "1", filter, visit); err == nil {
		t.Fatal("partial deletion succeeded")
	}
	check(134)
	if _, err := s.db.Exec("DROP TRIGGER skip_miss ON rest_request_logs"); err != nil {
		t.Fatal(err)
	}
	n = 0
	if err := s.RemoveWireRequests(ctx, "1", filter, visit); err != nil || n != 132 {
		t.Fatal(n, err)
	}
	check(2)
}

func TestWireJournalClear(t *testing.T) {
	s, _, rpc := seedWireJournal(t)
	n, err := s.DeleteFilteredRestRequests(context.Background(), "1", models.RequestLogFilter{Protocol: "http"})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	var kept int
	if err = s.db.Get(&kept, "SELECT count(*) FROM rest_request_logs WHERE project_id=2 OR request_uuid=$1", rpc); err != nil || kept != 2 {
		t.Fatal(kept, err)
	}
}

func TestWireJournalOnlyLoadsRepliesForFullEvents(t *testing.T) {
	s, id, _ := seedWireJournal(t)
	ctx := context.Background()
	if _, err := s.db.Exec(`UPDATE rest_request_logs SET recorded_response='{"body":"cmVwbHk="}' WHERE request_uuid=$1`, id); err != nil {
		t.Fatal(err)
	}
	row, err := s.GetWireRequest(ctx, "1", id)
	if err != nil || row == nil || row.Response == nil || string(row.Response.Body) != "reply" {
		t.Fatal(row, err)
	}
	for _, run := range []func(context.Context, string, models.RequestLogFilter, func(models.WireJournalEntry) error) error{s.FindWireRequests, s.RemoveWireRequests} {
		count := 0
		err := run(ctx, "1", models.RequestLogFilter{Path: "/hit"}, func(entry models.WireJournalEntry) error {
			if entry.UUID != id || entry.Response != nil {
				t.Fatal(entry)
			}
			count++
			return nil
		})
		if err != nil || count != 1 {
			t.Fatal(err, count)
		}
	}
	if row, err := s.GetWireRequest(ctx, "1", id); err != nil || row != nil {
		t.Fatal(row, err)
	}
}
