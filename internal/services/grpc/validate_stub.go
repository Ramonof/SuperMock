package grpc

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"SuperStub/internal/services/rest"
	"google.golang.org/protobuf/reflect/protoreflect"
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
	if err := compiled.ValidateStub(stub); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return false
	}
	if stub.ResponseTemplate && strings.Contains(stub.ResponseBody, "{{") {
		if err := rest.ValidateMessageTemplate(stub.ResponseBody); err != nil {
			http.Error(w, "invalid response template: "+err.Error(), http.StatusBadRequest)
			return false
		}
	}
	return true
}
