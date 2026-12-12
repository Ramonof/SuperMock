package grpc

import (
	"SuperStub/internal/domain/models"
	storageerrors "SuperStub/internal/storage"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gorilla/mux"
	"io"
	"log"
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

	fileName, err := createFileFromRequest(w, r)
	if err != nil {
		return
	}
	defer os.Remove(fileName)

	_, err = service.protoSaver.SaveProto(context.TODO(), projectId, fileName)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
}

func createFileFromRequest(w http.ResponseWriter, r *http.Request) (string, error) {
	r.ParseMultipartForm(10 << 20) //10 MB
	file, handler, err := r.FormFile("proto")
	if err != nil {
		log.Println("error retrieving file", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return "", err
	}
	defer file.Close()
	fileName := fmt.Sprintf("1_%s", handler.Filename)
	dst, err := os.Create(fileName)
	if err != nil {
		log.Println("error creating file", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return "", err
	}
	defer dst.Close()
	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return "", err
	}
	fmt.Fprintf(w, "uploaded file")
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
