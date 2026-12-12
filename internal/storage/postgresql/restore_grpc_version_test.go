package postgresql

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
)

func TestRestoreProtobufDefinition(t *testing.T) {
	s := auditTestStorage(t, 51)
	ctx := context.Background()
	source := `syntax="proto3"; package archive; message Item{} service Catalog {rpc Read(Item) returns(Item);}`
	if _, err := s.db.Exec("INSERT INTO grpc_protos(project_id,service_name,proto_file) VALUES(1,'archive',$1)", source); err != nil {
		t.Fatal(err)
	}
	head := func() int64 {
		t.Helper()
		h, err := s.ProjectVersions(ctx, 1, 0, 1)
		if err != nil || len(h) != 1 {
			t.Fatal(h, err)
		}
		return h[0].ID
	}
	first := head()
	restore := func(side string, want error) {
		t.Helper()
		_, err := s.RestoreVersionAsset(ctx, 1, first, models.VersionRestore{Head: head(), Asset: "grpc_proto", Key: "1", Side: side})
		if !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	restore("before", nil)
	if _, err := s.GetProtoByNameInProject(ctx, 1, "archive"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	restore("after", nil)
	record, err := s.GetProtoByNameInProject(ctx, 1, "archive")
	if err != nil || record.Id != 1 || record.ProtoFile != source {
		t.Fatal(record, err)
	}
	schema, err := grpcschema.Load(ctx, record, s)
	if err != nil || schema.Methods["/archive.Catalog/Read"] == nil {
		t.Fatal(schema, err)
	}
	h := head()
	restore("after", nil)
	if head() != h {
		t.Fatal("no-op changed history")
	}
	if _, err = s.db.Exec("INSERT INTO projects(name) VALUES('other'); UPDATE grpc_protos SET project_id=2 WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	h = head()
	restore("after", storage.ErrConflict)
	other, err := s.GetProtoByNameInProject(ctx, 2, "archive")
	if err != nil || other.Id != 1 || head() != h {
		t.Fatal(other, err)
	}
}
