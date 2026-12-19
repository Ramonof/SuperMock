package grpc

import (
	"errors"
	"net/http"
	"strconv"

	"SuperStub/internal/grpcschema"
	"github.com/gorilla/mux"
)

func (service *Grpc) ProjectDescriptorSet(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(mux.Vars(r)["project_id"])
	if err != nil || id <= 0 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	sources, ok := service.protoSaver.(sourceLister)
	if !ok {
		http.Error(w, "schema storage unavailable", 500)
		return
	}
	records, err := sources.ProjectProtoSources(r.Context(), id)
	if err != nil {
		http.Error(w, "cannot list project schemas", 500)
		return
	}
	if len(records) == 0 {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	data, err := grpcschema.ProjectDescriptorSet(r.Context(), records, sources)
	switch {
	case errors.Is(err, grpcschema.ErrDescriptorConflict):
		http.Error(w, err.Error(), 409)
	case errors.Is(err, grpcschema.ErrProjectSize):
		http.Error(w, err.Error(), 422)
	case err != nil:
		http.Error(w, "cannot export project schemas", 500)
	default:
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="grpc.dsc"`)
		_, _ = w.Write(data)
	}
}
