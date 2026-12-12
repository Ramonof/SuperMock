package grpc

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/services/rest"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

func (service *Grpc) validateStub(w http.ResponseWriter, r *http.Request, stub models.GrpcStub) bool {
	if strings.TrimSpace(stub.Name) == "" {
		http.Error(w, "stub name is required", http.StatusBadRequest)
		return false
	}
	method := protoreflect.FullName(stub.Path)
	if !method.IsValid() || method.Parent() == "" {
		http.Error(w, "expected Service.Method with optional package", http.StatusBadRequest)
		return false
	}
	schema, err := service.protoSaver.GetProtoByNameInProject(r.Context(), stub.ProjectId, string(method.Parent().Parent()))
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "upload the proto package to this project first", http.StatusBadRequest)
		return false
	}
	if err != nil {
		http.Error(w, "cannot load project proto", http.StatusInternalServerError)
		return false
	}
	reader, _ := service.protoSaver.(grpcschema.Reader)
	compiled, err := grpcschema.Load(r.Context(), schema, reader)
	if err != nil {
		http.Error(w, "stored proto is unreadable", http.StatusInternalServerError)
		return false
	}
	rpc := compiled.Methods["/"+string(method.Parent())+"/"+string(method.Name())]
	if rpc == nil {
		http.Error(w, "unknown protobuf method", http.StatusBadRequest)
		return false
	}
	if rpc.IsStreamingClient() || rpc.IsStreamingServer() {
		http.Error(w, "only unary RPCs are supported", http.StatusBadRequest)
		return false
	}
	if stub.StatusCode < 0 || stub.StatusCode > 16 {
		http.Error(w, "status_code must be a gRPC code between 0 and 16", http.StatusBadRequest)
		return false
	}
	if stub.StatusCode != 0 {
		if stub.ResponseTemplate {
			http.Error(w, "response_template requires an OK gRPC status", http.StatusBadRequest)
			return false
		}
		if strings.TrimSpace(stub.StatusReason) == "" || strings.ContainsRune(stub.StatusReason, 0) {
			http.Error(w, "a non-OK status requires a status_reason without null characters", http.StatusBadRequest)
			return false
		}
		return true
	}
	if stub.StatusReason != "" {
		http.Error(w, "status_reason requires a non-OK gRPC status", http.StatusBadRequest)
		return false
	}
	output := dynamicpb.NewMessage(rpc.Output())
	if stub.ResponseTemplate && strings.Contains(stub.ResponseBody, "{{") {
		if err := rest.ValidateMessageTemplate(stub.ResponseBody); err != nil {
			http.Error(w, "invalid response template: "+err.Error(), http.StatusBadRequest)
			return false
		}
		return true
	}
	if err := (protojson.UnmarshalOptions{Resolver: compiled.Types}).Unmarshal([]byte(stub.ResponseBody), output); err != nil {
		http.Error(w, "response_body does not match the protobuf output: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}
