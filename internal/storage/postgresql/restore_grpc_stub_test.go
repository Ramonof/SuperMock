package postgresql

import (
	"context"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
)

func TestRestoreGrpcStubAgainstCurrentSchemaAndMatchers(t *testing.T) {
	s := auditTestStorage(t, 52)
	ctx := context.Background()
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := s.db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	head := func() int64 {
		t.Helper()
		h, err := s.ProjectVersions(ctx, 1, 0, 1)
		if err != nil || len(h) != 1 {
			t.Fatal(h, err)
		}
		return h[0].ID
	}
	const original = `syntax="proto3";package demo;message Msg{string text=1;}service API{rpc Read(Msg)returns(Msg);}`
	run("INSERT INTO grpc_protos(project_id,service_name,proto_file) VALUES(1,'demo',$1)", original)
	run(`INSERT INTO grpc_stubs(project_id,name,path,response_body,request_matcher)
		VALUES(1,'test','demo.API.Read','{"text":"reply"}','{"equalToJson":"{}"}')`)
	first := head()
	run("UPDATE grpc_stubs SET response_body='',status_code=5,status_reason='absent'")
	second := head()
	restore := func(v int64, side string, want error) {
		t.Helper()
		_, err := s.RestoreVersionAsset(ctx, 1, v, models.VersionRestore{Head: head(), Asset: "grpc_stub", Key: "1", Side: side})
		if !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	restore(first, "before", nil)
	run(`INSERT INTO grpc_stubs(project_id,name,path,response_body,request_matcher)
		VALUES(1,'other','demo.API.Read','{}','{"equalToJson":"{}"}')`)
	h := head()
	restore(first, "after", storage.ErrConflict)
	if head() != h {
		t.Fatal("conflicting matcher created history")
	}
	run("DELETE FROM grpc_stubs WHERE name='other'")
	run(`UPDATE grpc_protos SET proto_file='syntax="proto3";package demo;message Msg{int32 number=1;}service API{rpc Read(Msg)returns(Msg);}'`)
	h = head()
	restore(first, "after", storage.ErrConflict)
	if head() != h {
		t.Fatal("incompatible response created history")
	}
	restore(second, "after", nil)
	record, err := s.GrpcStub(ctx, "1", "1")
	if err != nil || record.StatusCode != 5 || record.StatusReason != "absent" || record.RequestMatcher == nil {
		t.Fatal(record, err)
	}
	run("UPDATE grpc_protos SET proto_file=$1", original)
	restore(first, "after", nil)
	record, err = s.GrpcStub(ctx, "1", "1")
	if err != nil || record.ResponseBody != `{"text":"reply"}` || record.StatusCode != 0 {
		t.Fatal(record, err)
	}
	run("INSERT INTO projects(name) VALUES('other'); UPDATE grpc_stubs SET project_id=2 WHERE id=1")
	restore(first, "after", storage.ErrConflict)
}
