package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"google.golang.org/grpc/metadata"
)

const testProto = `syntax = "proto3";
package example.v1;
message Request { string name = 1; }
message Response { string message = 1; }
service Greeter { rpc Hello(Request) returns (Response); }
`

func TestProtoDescriptorCacheReusesParsedDescriptor(t *testing.T) {
	cache := &protoDescriptorCache{}
	record := models.GrpcProto{Id: 17, ProtoFile: testProto}
	first, err := cache.get(context.Background(), record, nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cache.get(context.Background(), record, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("descriptor cache returned a different descriptor on the second lookup")
	}
	if first.Methods["/example.v1.Greeter/Hello"] == nil {
		t.Fatal("expected Greeter service in descriptor")
	}
	record.ProtoFile = strings.Replace(testProto, "rpc Hello", "rpc Restored", 1)
	changed, err := cache.get(context.Background(), record, nil)
	if err != nil || changed.Methods["/example.v1.Greeter/Restored"] == nil || changed.Methods["/example.v1.Greeter/Hello"] != nil || len(cache.order) != 1 {
		t.Fatal(changed, err)
	}
}

type cachedDescriptorBytes []byte

func (b cachedDescriptorBytes) ChangedDescriptor(_ context.Context, _ int, known []byte) ([]byte, error) {
	hash := sha256.Sum256(b)
	if bytes.Equal(hash[:], known) {
		return nil, nil
	}
	return b, nil
}

func TestCachedDescriptorFollowsBinaryChangesAtSameID(t *testing.T) {
	ctx := context.Background()
	cache := new(protoDescriptorCache)
	var previous *grpcschema.Schema
	for _, method := range []string{"Hello", "Restored", "Hello"} {
		source := strings.Replace(testProto, "rpc Hello", "rpc "+method, 1)
		spec, err := grpcschema.Load(ctx, models.GrpcProto{ProtoFile: source}, nil)
		if err != nil {
			t.Fatal(err)
		}
		data, err := spec.DescriptorSet()
		if err != nil {
			t.Fatal(err)
		}
		record := models.GrpcProto{Id: 23}
		a, err := cache.get(ctx, record, cachedDescriptorBytes(data))
		if err != nil || a == previous || a.Methods["/example.v1.Greeter/"+method] == nil {
			t.Fatal(a, err)
		}
		b, err := cache.get(ctx, record, cachedDescriptorBytes(data))
		if err != nil || a != b {
			t.Fatal("unchanged descriptor recompiled", err)
		}
		previous = a
	}
}

type protoLookup struct {
	global, scoped string
	projectID      int
}

func (p *protoLookup) GetProtoByName(_ context.Context, name string) (models.GrpcProto, error) {
	p.global = name
	return models.GrpcProto{ServiceName: name}, nil
}
func (p *protoLookup) GetProtoByNameInProject(_ context.Context, projectID int, name string) (models.GrpcProto, error) {
	p.projectID, p.scoped = projectID, name
	return models.GrpcProto{ProjectId: projectID, ServiceName: name}, nil
}

func TestGetProtoForRPCUsesProjectMetadata(t *testing.T) {
	provider := &protoLookup{}
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-project-id", "23"))
	record, err := getProtoForRPC(ctx, provider, "example.v1")
	if err != nil {
		t.Fatal(err)
	}
	if record.ProjectId != 23 || provider.projectID != 23 || provider.scoped != "example.v1" {
		t.Fatalf("unexpected project scoped lookup: %#v, %#v", record, provider)
	}
}
