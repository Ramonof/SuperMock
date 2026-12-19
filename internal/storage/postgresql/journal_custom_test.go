package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
)

type journalTestMatcher struct{ failAt int64 }

func (m journalTestMatcher) MatchRecord(_ context.Context, entry models.RestRequestLog) (bool, error) {
	if entry.ID == m.failAt {
		return false, errors.New("injected matcher error")
	}
	return entry.Method == "GET" && entry.Path == "/catalog" && entry.RequestFields != nil &&
		entry.RequestFields.Host == "match.test", nil
}

func TestJournalCustomMatcherRespectsLimitScopeAndRollback(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_fields)
		SELECT 1,'GET','/catalog',200,true,'{"host":"match.test"}'::jsonb FROM generate_series(1,130);
		INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_fields,grpc_code) VALUES
		(1,'GET','/catalog',200,true,NULL,NULL),
		(1,'GET','/catalog',200,true,'{"host":"match.test"}',0),
		(2,'GET','/catalog',200,true,'{"host":"match.test"}',NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	s := Storage{db: db}
	ctx := context.Background()
	f := models.RequestLogFilter{Custom: journalTestMatcher{}}
	entries, err := s.FindRestRequests(ctx, "1", f, 1)
	if err != nil || len(entries) != 1 || entries[0].ID != 130 || entries[0].RequestFields != nil {
		t.Fatal(entries, err)
	}
	f.Custom = journalTestMatcher{failAt: 130}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", f); err == nil || n != 0 {
		t.Fatal(n, err)
	}
	f.Custom = journalTestMatcher{}
	if n, err := s.CountRestRequests(ctx, "1", f); err != nil || n != 130 {
		t.Fatal("partial delete", n, err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", f); err != nil || n != 130 {
		t.Fatal(n, err)
	}
	for project, want := range map[string]int64{"1": 2, "2": 1} {
		if n, err := s.CountRestRequests(ctx, project, models.RequestLogFilter{}); err != nil || n != want {
			t.Fatal(project, n, err)
		}
	}
}

type journalBodyMatcher struct{}

func (journalBodyMatcher) NeedsRequestBody() bool { return true }
func (journalBodyMatcher) MatchRecord(_ context.Context, entry models.RestRequestLog) (bool, error) {
	return entry.RequestBody != nil && *entry.RequestBody == `{"id":7}` || entry.Path == "/other", nil
}

func TestJournalCustomBodyIsOptionalAndNotReturned(t *testing.T) {
	db := journalTestDB(t)
	_, err := db.Exec(`INSERT INTO rest_request_logs(project_id,method,path,status,matched,request_body) VALUES
 (1,'POST','/one',200,true,'{"id":7}'),
 (1,'POST','/two',200,true,'{"id":8}'),
 (1,'POST','/other',200,true,NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	s := Storage{db: db}
	ctx := context.Background()
	filter := models.RequestLogFilter{Custom: journalBodyMatcher{}}
	entries, err := s.FindRestRequests(ctx, "1", filter, 10)
	if err != nil || len(entries) != 2 || entries[0].Path != "/other" || entries[1].Path != "/one" || entries[1].RequestBody != nil {
		t.Fatal(entries, err)
	}
	if n, err := s.CountRestRequests(ctx, "1", filter); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if n, err := s.DeleteFilteredRestRequests(ctx, "1", filter); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
