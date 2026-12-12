package grpc

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"

	"SuperStub/internal/grpcschema"
	"github.com/gorilla/mux"
)

type descriptorWriter interface {
	ReplaceDescriptorSet(context.Context, int, []byte, []string) error
}

func (service *Grpc) UploadDescriptor(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	id, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || id <= 0 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, grpcschema.MaxBytes))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "descriptor set exceeds 16 MiB", 413)
		return
	}
	if err != nil {
		http.Error(w, "cannot read descriptor set", 400)
		return
	}
	schema, err := grpcschema.Parse(data)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	writer, ok := service.protoSaver.(descriptorWriter)
	if !ok {
		http.Error(w, "descriptor storage unavailable", 500)
		return
	}
	err = writer.ReplaceDescriptorSet(r.Context(), id, data, schema.Packages)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		http.NotFound(w, r)
	case errors.Is(err, grpcschema.ErrPackageConflict):
		http.Error(w, err.Error(), 409)
	case err != nil:
		http.Error(w, "cannot save descriptor set", 500)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

func (service *Grpc) MethodDescriptorSet(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id, err := strconv.Atoi(params["project_id"])
	if err != nil || id < 1 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	schema, rpc := service.unaryMethod(r.Context(), w, id, params["method"])
	if rpc == nil {
		return
	}
	data, err := schema.DescriptorSet()
	if err != nil {
		http.Error(w, "cannot encode descriptor set", 500)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+string(rpc.FullName())+`.protoset"`)
	w.Write(data)
}
