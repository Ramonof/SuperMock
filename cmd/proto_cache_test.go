package app

import (
	"context"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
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
