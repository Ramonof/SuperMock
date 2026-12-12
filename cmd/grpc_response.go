package app

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
)

func populateGrpcResponse(ctx context.Context, path string, stub models.GrpcStub, input, output proto.Message, types *dynamicpb.Types) error {
	data := []byte(stub.ResponseBody)
	if stub.ResponseTemplate {
		body, err := (protojson.MarshalOptions{Resolver: types}).Marshal(input)
		if err != nil {
			return status.Error(codes.Internal, "cannot encode protobuf request for response template")
		}
		req := &http.Request{Method: http.MethodPost, URL: &url.URL{Path: path}, Header: make(http.Header)}
		md, _ := metadata.FromIncomingContext(ctx)
		if authority := md.Get(":authority"); len(authority) > 0 {
			req.Host = authority[0]
		}
		for name, values := range md {
			if strings.HasPrefix(name, ":") {
				continue
			}
			for _, v := range values {
				if strings.HasSuffix(name, "-bin") {
					v = base64.StdEncoding.EncodeToString([]byte(v))
				}
				req.Header.Add(name, v)
			}
		}
		data, err = rest.RenderMessageTemplate(stub.ResponseBody, req, body)
		if err != nil {
			return status.Error(codes.Internal, "cannot render gRPC response template")
		}
	}
	err := (protojson.UnmarshalOptions{Resolver: types, DiscardUnknown: !stub.ResponseTemplate}).Unmarshal(data, output)
	if err != nil && stub.ResponseTemplate {
		return status.Error(codes.Internal, "rendered response does not match the protobuf output")
	}
	return err
}
