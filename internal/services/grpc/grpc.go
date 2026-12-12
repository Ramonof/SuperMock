package grpc

import (
	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	storageerrors "SuperStub/internal/storage"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
)

type StubSaver interface {
	SaveGrpcStub(
		ctx context.Context,
		stub models.GrpcStub,
	) (models.GrpcStub, error)
}

type StubProvider interface {
	GrpcStub(
		ctx context.Context,
		projectId string,
		stubId string,
	) (models.GrpcStub, error)
	GrpcStubs(
		ctx context.Context,
		projectId string,
	) ([]models.GrpcStub, error)
}

type StubUpdater interface {
	UpdateGrpcStub(
		ctx context.Context,
		stub models.GrpcStub,
	) (int64, error)
}

type StubDeleter interface {
	DeleteGrpcStub(
		ctx context.Context,
		projectId string,
		stubId string,
	) (int64, error)
}

type ProtoSaver interface {
	GetProtoByNameInProject(context.Context, int, string) (models.GrpcProto, error)
	SaveProto(
		ctx context.Context,
		projectId string,
		fileName string,
	) (int64, error)
}

const protoUploadMaxBytes = 10 << 20

var errProtoUploadTooLarge = errors.New("proto upload exceeds 10 MiB limit")

type Grpc struct {
	log          *slog.Logger
	stubSaver    StubSaver
	stubProvider StubProvider
	stubUpdater  StubUpdater
	stubDeleter  StubDeleter

	protoSaver ProtoSaver
}

func New(log *slog.Logger, stubSaver StubSaver, stubProvider StubProvider, updater StubUpdater, deleter StubDeleter, protoSaver ProtoSaver) *Grpc {
	return &Grpc{log, stubSaver, stubProvider, updater, deleter, protoSaver}
}

func (service *Grpc) GetAllGrpcStubs(w http.ResponseWriter, r *http.Request) {
	var stubs []models.GrpcStub
	params := mux.Vars(r)
	projectId := params["project_id"]
	stubs, err := service.stubProvider.GrpcStubs(context.TODO(), projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	json.NewEncoder(w).Encode(stubs)
}

func (service *Grpc) GetGrpcStubById(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]
	stub, err := service.stubProvider.GrpcStub(context.TODO(), projectId, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
		} else {
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
		return
	}
	json.NewEncoder(w).Encode(stub)
}

func (service *Grpc) CreateGrpcStub(w http.ResponseWriter, r *http.Request) {
	var stub models.GrpcStub
	params := mux.Vars(r)
	projectId := params["project_id"]
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ProjectId, err = strconv.Atoi(projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !service.validateStub(w, r, stub) {
		return
	}
	stub, err = service.stubSaver.SaveGrpcStub(r.Context(), stub)
	if err != nil {
		if errors.Is(err, storageerrors.ErrConflict) {
			http.Error(w, "a gRPC stub with this name or method already exists in the project", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_ = json.NewEncoder(w).Encode(stub)
}

func (service *Grpc) UpdateGrpcStub(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]
	var stub models.GrpcStub
	err := json.NewDecoder(r.Body).Decode(&stub)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ProjectId, err = strconv.Atoi(projectId)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	stub.ID, err = strconv.Atoi(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if !service.validateStub(w, r, stub) {
		return
	}
	updated, err := service.stubUpdater.UpdateGrpcStub(r.Context(), stub)
	if err != nil {
		if errors.Is(err, storageerrors.ErrConflict) {
			http.Error(w, "a gRPC stub with this name or method already exists in the project", http.StatusConflict)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if updated == 0 {
		http.NotFound(w, r)
		return
	}
	if saved, readErr := service.stubProvider.GrpcStub(r.Context(), projectId, id); readErr == nil {
		stub.CreatedAt = saved.CreatedAt
	}
	_ = json.NewEncoder(w).Encode(stub)
}

func (service *Grpc) DeleteGrpcStub(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	id := params["id"]
	projectId := params["project_id"]

	deleted, err := service.stubDeleter.DeleteGrpcStub(r.Context(), projectId, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if deleted == 0 {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (service *Grpc) UploadProto(w http.ResponseWriter, r *http.Request) {
	params := mux.Vars(r)
	projectId := params["project_id"]

	if id, err := strconv.Atoi(projectId); err != nil || id < 1 {
		http.Error(w, "invalid project ID", 400)
		return
	}
	fileName, err := createFileFromRequest(r)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.Is(err, errProtoUploadTooLarge) || errors.As(err, &maxErr) {
			http.Error(w, "proto upload exceeds 10 MiB limit", http.StatusRequestEntityTooLarge)
		} else {
			http.Error(w, "invalid proto upload", http.StatusBadRequest)
		}
		return
	}
	defer os.Remove(fileName)

	id, err := service.protoSaver.SaveProto(r.Context(), projectId, fileName)
	if err != nil {
		if errors.Is(err, storageerrors.ErrConflict) {
			http.Error(w, "a proto package with this name already exists in the project", http.StatusConflict)
			return
		}
		if errors.Is(err, grpcschema.ErrInvalidSource) {
			http.Error(w, err.Error(), 400)
			return
		}
		http.Error(w, "failed to save proto definition", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]int64{"id": id})
}

func createFileFromRequest(r *http.Request) (string, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, protoUploadMaxBytes)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		return "", err
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("proto")
	if err != nil {
		return "", err
	}
	defer file.Close()
	dst, err := os.CreateTemp("", "supermock-proto-*.proto")
	if err != nil {
		return "", err
	}
	fileName := dst.Name()
	keepFile := false
	defer func() {
		if !keepFile {
			_ = os.Remove(fileName)
		}
	}()
	n, copyErr := io.Copy(dst, io.LimitReader(file, protoUploadMaxBytes+1))
	closeErr := dst.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if n > protoUploadMaxBytes {
		return "", errProtoUploadTooLarge
	}
	if closeErr != nil {
		return "", closeErr
	}
	keepFile = true
	return fileName, nil
}

//func (service *Grpc) ServeStub(w http.ResponseWriter, r *http.Request) {
//	var stubs []models.GrpcStub
//	params := mux.Vars(r)
//	projectId := params["project_id"]
//	path := params["path"]
//	stubs, err := service.stubProvider.Stubs(context.TODO(), projectId)
//	if err != nil {
//		http.Error(w, err.Error(), http.StatusInternalServerError)
//		return
//	}
//
//	for _, stub := range stubs {
//		if stub.Path == path {
//			var jsonMap map[string]interface{}
//			json.Unmarshal([]byte(stub.ResponseBody), &jsonMap)
//			json.NewEncoder(w).Encode(jsonMap)
//			return
//		}
//	}
//
//	http.Error(w, "No such stub", http.StatusBadRequest)
//}
