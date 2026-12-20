package postgresql

import (
	"context"
	"testing"

	"SuperStub/internal/domain/models"
)

func seedWireJournal(t *testing.T) (*Storage, string, string) {
	t.Helper()
	s := auditTestStorage(t, 108)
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
