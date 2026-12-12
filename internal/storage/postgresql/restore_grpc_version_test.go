package postgresql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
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

func descriptorWithMethods(t *testing.T, packages ...string) []byte {
	t.Helper()
	set := new(descriptorpb.FileDescriptorSet)
	for _, p := range packages {
		msg := proto.String("." + p + ".Item")
		set.File = append(set.File, &descriptorpb.FileDescriptorProto{Name: proto.String(p + ".proto"), Package: proto.String(p), Syntax: proto.String("proto3"),
			MessageType: []*descriptorpb.DescriptorProto{{Name: proto.String("Item")}},
			Service:     []*descriptorpb.ServiceDescriptorProto{{Name: proto.String("Catalog"), Method: []*descriptorpb.MethodDescriptorProto{{Name: proto.String("Get"), InputType: msg, OutputType: msg}}}},
		})
	}
	data, err := proto.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestRestoreDescriptorAndOriginalPackageRegistrations(t *testing.T) {
	s := auditTestStorage(t, 51)
	ctx := context.Background()
	old := descriptorWithMethods(t, "inventory", "checkout")
	newSet := descriptorWithMethods(t, "inventory", "pricing")
	upload := func(data []byte, packages ...string) {
		t.Helper()
		if err := s.ReplaceDescriptorSet(ctx, 1, data, packages); err != nil {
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
	upload(old, "inventory", "checkout")
	first := head()
	raw, err := os.ReadFile("../../../migrations/52_grpc_descriptor_fingerprints.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(string(raw)); err != nil {
		t.Fatal(err)
	}
	inventory, err := s.GetProtoByNameInProject(ctx, 1, "inventory")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := s.GetProtoByNameInProject(ctx, 1, "checkout")
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(old)
	if data, err := s.ChangedDescriptor(ctx, inventory.Id, digest[:]); err != nil || data != nil {
		t.Fatal("backfilled fingerprint", data, err)
	}
	upload(newSet, "inventory", "pricing")
	second := head()
	restore := func(v int64, side, compare string, want error) {
		t.Helper()
		_, err := s.RestoreVersionAsset(ctx, 1, v, models.VersionRestore{Head: head(), Asset: "grpc_descriptor", Key: "1", Side: side, Compare: compare})
		if !errors.Is(err, want) {
			t.Fatal(err)
		}
	}
	if _, err = s.db.Exec("INSERT INTO grpc_protos(project_id,service_name,proto_file) VALUES(1,'checkout','standalone')"); err != nil {
		t.Fatal(err)
	}
	blocked := head()
	restore(first, "after", "", storage.ErrConflict)
	if head() != blocked {
		t.Fatal("partial descriptor restore")
	}
	if _, err = s.GetProtoByNameInProject(ctx, 1, "pricing"); err != nil {
		t.Fatal("active descriptor lost during conflict", err)
	}
	if _, err = s.db.Exec("DELETE FROM grpc_protos WHERE service_name='checkout'"); err != nil {
		t.Fatal(err)
	}
	restore(second, "before", "", nil)
	for _, record := range []models.GrpcProto{inventory, checkout} {
		actual, err := s.GetProtoByNameInProject(ctx, 1, record.ServiceName)
		if err != nil || actual.Id != record.Id {
			t.Fatal(actual, err)
		}
		schema, err := grpcschema.Load(ctx, actual, s)
		if err != nil || schema.Methods["/"+record.ServiceName+".Catalog/Get"] == nil {
			t.Fatal(schema, err)
		}
		if data, err := s.ChangedDescriptor(ctx, actual.Id, nil); err != nil || !bytes.Equal(data, old) {
			t.Fatal(data, err)
		}
	}
	if _, err = s.GetProtoByNameInProject(ctx, 1, "pricing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	h := head()
	restore(first, "after", "", nil)
	if head() != h {
		t.Fatal("no-op created version")
	}
	checkCurrent := func(want string) {
		t.Helper()
		diff, err := s.ProjectVersionDiff(ctx, 1, first, false, "grpc_descriptor", "1")
		if err != nil || len(diff.Changes) != 1 || diff.Changes[0].CurrentSide != want {
			t.Fatal(diff, err)
		}
	}
	checkCurrent("after")
	if _, err := s.db.Exec("DELETE FROM grpc_protos WHERE id=$1", checkout.Id); err != nil {
		t.Fatal(err)
	}
	checkCurrent("")
	restore(first, "after", "", nil)
	checkCurrent("after")
	upload(newSet, "inventory", "pricing")
	restore(first, "before", "latest", nil)
	if _, err = s.GetProtoByNameInProject(ctx, 1, "checkout"); err != nil {
		t.Fatal(err)
	}
	restore(first, "before", "", nil)
	if _, err = s.GetProtoByNameInProject(ctx, 1, "inventory"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
