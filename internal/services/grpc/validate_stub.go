package grpc

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
	"github.com/jhump/protoreflect/desc/protoparse"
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
	if !method.IsValid() || method.Parent().Parent() == "" {
		http.Error(w, "expected package.Service.Method", http.StatusBadRequest)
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
	parser := protoparse.Parser{Accessor: protoparse.FileContentsFromMap(map[string]string{"service.proto": schema.ProtoFile})}
	files, err := parser.ParseFiles("service.proto")
	if err != nil {
		http.Error(w, "stored proto is unreadable", http.StatusInternalServerError)
		return false
	}
	svc := files[0].FindService(string(method.Parent()))
	if svc == nil {
		http.Error(w, "unknown protobuf service", http.StatusBadRequest)
		return false
	}
	rpc := svc.FindMethodByName(string(method.Name()))
	if rpc == nil {
		http.Error(w, "unknown protobuf method", http.StatusBadRequest)
		return false
	}
	if rpc.IsClientStreaming() || rpc.IsServerStreaming() {
		http.Error(w, "only unary RPCs are supported", http.StatusBadRequest)
		return false
	}
	if stub.StatusCode < 0 || stub.StatusCode > 16 {
		http.Error(w, "status_code must be a gRPC code between 0 and 16", http.StatusBadRequest)
		return false
	}
	if stub.StatusCode != 0 {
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
	output := dynamicpb.NewMessage(rpc.GetOutputType().UnwrapMessage())
	if err := protojson.Unmarshal([]byte(stub.ResponseBody), output); err != nil {
		http.Error(w, "response_body does not match the protobuf output: "+err.Error(), http.StatusBadRequest)
		return false
	}
	return true
}
