package app

import (
	"SuperStub/internal/domain/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func matchGrpcRequest(stubs []models.GrpcStub, message proto.Message) (models.GrpcStub, error) {
	var body *models.RequestBody
	for _, stub := range stubs {
		if stub.RequestMatcher == nil {
			return stub, nil
		}
		if body == nil {
			data, err := protojson.Marshal(message)
			if err != nil {
				return models.GrpcStub{}, status.Error(codes.Internal, "cannot encode RPC input as JSON")
			}
			body = models.NewRequestBody(data, "application/json")
		}
		if stub.RequestMatcher.Matches(body) {
			return stub, nil
		}
	}
	return models.GrpcStub{}, status.Error(codes.NotFound, "no gRPC stub matched this request")
}
