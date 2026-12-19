package app

import (
	"context"

	"SuperStub/internal/domain/models"
	grpcservice "SuperStub/internal/services/grpc"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

func populateGrpcResponse(ctx context.Context, path string, stub models.GrpcStub, input, output proto.Message, types *dynamicpb.Types) error {
	return grpcservice.PopulateResponse(ctx, path, stub, input, output, types)
}
