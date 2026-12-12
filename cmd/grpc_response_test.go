package app

import (
	"context"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/dynamicpb"
)

func TestGrpcResponseTemplateOutputAndErrors(t *testing.T) {
	s, err := grpcschema.Load(context.Background(), models.GrpcProto{ProtoFile: testProto}, nil)
	if err != nil {
		t.Fatal(err)
	}
	method := s.Methods["/example.v1.Greeter/Hello"]
	req, resp := dynamicpb.NewMessage(method.Input()), dynamicpb.NewMessage(method.Output())
	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("x-tag", "a&b"))
	for _, tc := range []struct {
		body    string
		enabled bool
		code    codes.Code
		want    string
	}{
		{`{"message":"{{request.headers.x-tag}}"}`, true, codes.OK, "a&b"},
		{`{"message":"{{request.headers.x-tag}}"}`, false, codes.OK, "{{request.headers.x-tag}}"},
		{`{"typo":{{jsonPath request.body '$.name'}}}`, true, codes.Internal, ""},
		{`{"message":{{request.body}}}`, true, codes.Internal, ""},
	} {
		err := populateGrpcResponse(ctx, "/example.v1.Greeter/Hello", models.GrpcStub{ResponseBody: tc.body, ResponseTemplate: tc.enabled}, req, resp, s.Types)
		if status.Code(err) != tc.code {
			t.Fatalf("%s: %v", tc.body, err)
		}
		if err == nil && resp.Get(method.Output().Fields().ByName("message")).String() != tc.want {
			t.Fatalf("%s: %v", tc.body, resp)
		}
	}
}
