package postgresql

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/grpcschema"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestSchemaUploadVersionActors(t *testing.T) {
	s := auditTestStorage(t, 51)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "catalog.proto")
	if err := os.WriteFile(path, []byte(`syntax="proto3"; package catalog; message Item {}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveProto(audit.WithActor(ctx, "alice"), "1", path); err != nil {
		t.Fatal(err)
	}
	packages := []string{"orders", "checkout"}
	descriptors := &descriptorpb.FileDescriptorSet{}
	for _, name := range packages {
		descriptors.File = append(descriptors.File, &descriptorpb.FileDescriptorProto{Name: proto.String(name + ".proto"), Package: proto.String(name), Syntax: proto.String("proto3")})
	}
	payload, err := proto.Marshal(descriptors)
	if err != nil {
		t.Fatal(err)
	}
	bob := audit.WithActor(ctx, "bob")
	if err = s.ReplaceDescriptorSet(bob, 1, payload, packages); err != nil {
		t.Fatal(err)
	}
	if err = s.ReplaceDescriptorSet(bob, 1, payload, []string{"catalog"}); !errors.Is(err, grpcschema.ErrPackageConflict) {
		t.Fatal(err)
	}
	h, err := s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(h) != 2 {
		t.Fatal(h, err)
	}
	if h[0].Actor == nil || *h[0].Actor != "bob" || h[0].Count != 3 || h[1].Actor == nil || *h[1].Actor != "alice" || h[1].Count != 1 {
		t.Fatal(h)
	}
	if err = s.ReplaceDescriptorSet(ctx, 1, payload, packages); err != nil {
		t.Fatal(err)
	}
	h, err = s.ProjectVersions(ctx, 1, 0, 10)
	if err != nil || len(h) != 3 || h[0].Actor != nil || h[0].Count != 6 {
		t.Fatal(h, err)
	}
}
