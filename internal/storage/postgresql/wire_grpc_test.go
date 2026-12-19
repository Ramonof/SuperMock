package postgresql

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/storage"
)

func TestWireGRPCPublication(t *testing.T) {
	s := auditTestStorage(t, 79)
	ctx := context.Background()
	httpStub := models.RestStub{Name: "http", Type: "text", Method: "GET", Path: "/hello", ResponseBody: "ok", ResponseStatus: 200, ResponseSequence: "[]", QueryParams: "{}"}
	stub := models.GrpcStub{Name: "a", ProjectId: 500, ID: 999, Path: "inventory.Catalog.Get", ResponseBody: "{}"}
	rpc := &models.WireGRPC{Descriptor: descriptorWithMethods(t, "inventory", "billing"), Stubs: []models.GrpcStub{stub}}
	docs := models.WireDocuments{GRPC: rpc}
	id, _, err := s.CreateWireProjectWithDocuments(ctx, "mixed", 0, []models.RestStub{httpStub}, docs)
	if err != nil {
		t.Fatal(err)
	}
	read := func(want string) []models.GrpcStub {
		t.Helper()
		sources, err := s.ProjectProtoSources(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		data, err := grpcschema.ProjectDescriptorSet(ctx, sources, s)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := s.GrpcStubs(ctx, strconv.Itoa(id))
		if err != nil {
			t.Fatal(err)
		}
		tag, err := grpcschema.ProjectTag(data, rows)
		if err != nil || tag != want {
			t.Fatal(tag, want, err)
		}
		return rows
	}
	original := rpc.SavedTag
	rows := read(original)
	if len(rows) != 1 || rows[0].ProjectId != id || rows[0].ID == 999 {
		t.Fatal(rows)
	}
	firstID := rows[0].ID
	rpc.IfMatch = original
	rpc.Stubs[0].StatusCode = 14
	rpc.Stubs[0].StatusReason = "offline"
	docs.GRPCOnly = true
	put := func() error {
		_, err := s.ReplaceWireMappingsWithDocuments(ctx, id, nil, func([]models.RestStub) error { t.Fatal("unexpected HTTP update"); return nil }, docs)
		return err
	}
	if err = put(); err != nil {
		t.Fatal(err)
	}
	updated := rpc.SavedTag
	if got := read(updated); got[0].ID != firstID || got[0].StatusCode != 14 || updated == original {
		t.Fatal(got)
	}
	if err = put(); !errors.Is(err, grpcschema.ErrVersionChanged) {
		t.Fatal("missing concurrency check", err)
	}
	rpc.IfMatch = updated
	rpc.Descriptor = descriptorWithMethods(t, "inventory")
	duplicate := stub
	duplicate.Name = "b"
	rpc.Stubs = append(rpc.Stubs, duplicate)
	if err = put(); !errors.Is(err, storage.ErrConflict) {
		t.Fatal("duplicate matcher", err)
	}
	read(updated)
	rpc.Stubs = []models.GrpcStub{stub}
	docs.GRPCOnly = false
	bad := httpStub
	bad.Name = "conflicting"
	if _, err = s.ReplaceWireMappingsWithDocuments(ctx, id, []models.RestStub{httpStub, bad}, func([]models.RestStub) error { return nil }, docs); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	read(updated)
	docs.GRPCOnly = true
	rpc.Stubs = []models.GrpcStub{}
	if err = put(); err != nil {
		t.Fatal(err)
	}
	if got := read(rpc.SavedTag); len(got) != 0 {
		t.Fatal(got)
	}
	if got, err := s.Stubs(ctx, strconv.Itoa(id)); err != nil || len(got) != 1 || got[0].Name != "http" {
		t.Fatal(got, err)
	}
}

func TestWireGRPCPreservesNativeSource(t *testing.T) {
	s := auditTestStorage(t, 79)
	ctx := context.Background()
	const source = `syntax="proto3";package inventory;message Item{} service Catalog {rpc Get(Item) returns(Item);}`
	if _, err := s.db.Exec("INSERT INTO grpc_protos(project_id,service_name,proto_file) VALUES(1,'inventory',$1)", source); err != nil {
		t.Fatal(err)
	}
	records, err := s.ProjectProtoSources(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	data, err := grpcschema.ProjectDescriptorSet(ctx, records, s)
	if err != nil {
		t.Fatal(err)
	}
	tag, err := grpcschema.ProjectTag(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	rpc := &models.WireGRPC{IfMatch: tag, Descriptor: data, Stubs: []models.GrpcStub{{Name: "ok", Path: "inventory.Catalog.Get", ResponseBody: "{}"}}}
	put := func() error {
		_, err := s.ReplaceWireMappingsWithDocuments(ctx, 1, nil, nil, models.WireDocuments{GRPC: rpc, GRPCOnly: true})
		return err
	}
	if err = put(); err != nil {
		t.Fatal(err)
	}
	rpc.IfMatch = rpc.SavedTag
	rpc.Descriptor = descriptorWithMethods(t, "inventory")
	if err = put(); !errors.Is(err, grpcschema.ErrPackageConflict) {
		t.Fatal(err)
	}
	if got, err := s.ProjectProtoSources(ctx, 1); err != nil || len(got) != 1 || got[0].ProtoFile != source {
		t.Fatal(got, err)
	}
}
