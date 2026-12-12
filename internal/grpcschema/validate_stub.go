package grpcschema

import (
	"errors"
	"fmt"
	"strings"

	"SuperStub/internal/domain/models"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// ValidateStub checks that the active method can serve the stored response.
// Templated responses are decoded after rendering for the particular request.
func (s *Schema) ValidateStub(stub models.GrpcStub) error {
	method := protoreflect.FullName(stub.Path)
	rpc := s.Methods["/"+string(method.Parent())+"/"+string(method.Name())]
	if rpc == nil {
		return errors.New("unknown protobuf method")
	}
	if rpc.IsStreamingClient() || rpc.IsStreamingServer() {
		return errors.New("only unary RPCs are supported")
	}
	if stub.StatusCode < 0 || stub.StatusCode > 16 {
		return errors.New("status_code must be a gRPC code between 0 and 16")
	}
	if stub.StatusCode != 0 {
		if stub.ResponseTemplate {
			return errors.New("response_template requires an OK gRPC status")
		}
		if strings.TrimSpace(stub.StatusReason) == "" || strings.ContainsRune(stub.StatusReason, 0) {
			return errors.New("a non-OK status requires a status_reason without null characters")
		}
		return nil
	}
	if stub.StatusReason != "" {
		return errors.New("status_reason requires a non-OK gRPC status")
	}
	if stub.ResponseTemplate && strings.Contains(stub.ResponseBody, "{{") {
		return nil
	}
	if err := (protojson.UnmarshalOptions{Resolver: s.Types}).Unmarshal([]byte(stub.ResponseBody), dynamicpb.NewMessage(rpc.Output())); err != nil {
		return fmt.Errorf("response_body does not match the protobuf output: %w", err)
	}
	return nil
}
