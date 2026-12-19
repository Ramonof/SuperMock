package app

import (
	"SuperStub/internal/domain/models"
	grpcservice "SuperStub/internal/services/grpc"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func matchGrpcRequest(stubs []models.GrpcStub, message proto.Message, encoder protojson.MarshalOptions) (models.GrpcStub, error) {
	return grpcservice.MatchRequest(stubs, message, encoder)
}
