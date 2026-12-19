package grpc

import (
	"bytes"
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/grpcschema"
	"github.com/gorilla/mux"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/descriptorpb"
)

type projectSchemas struct {
	ProtoSaver
	records []models.GrpcProto
	binary  []byte
}

func (s *projectSchemas) ProjectProtoSources(_ context.Context, id int) ([]models.GrpcProto, error) {
	if id == 7 {
		return s.records, nil
	}
	if id == 8 {
		return nil, nil
	}
	return nil, errors.New("offline")
}

func (s *projectSchemas) DescriptorForProto(_ context.Context, id int) ([]byte, error) {
	if id != 3 {
		return nil, errors.New("unknown source")
	}
	return s.binary, nil
}

func TestProjectDescriptorDownload(t *testing.T) {
	first := `syntax="proto3"; package orders; import "google/protobuf/empty.proto"; service API {rpc Get(google.protobuf.Empty) returns(google.protobuf.Empty);}`
	second := `syntax="proto3"; package catalog; import "google/protobuf/empty.proto"; service API {rpc List(google.protobuf.Empty) returns(google.protobuf.Empty);}`
	schema, err := grpcschema.Load(context.Background(), models.GrpcProto{ProtoFile: validationProto}, nil)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := schema.DescriptorSet()
	if err != nil {
		t.Fatal(err)
	}
	store := &projectSchemas{records: []models.GrpcProto{{Id: 1, ProtoFile: first}, {Id: 2, ProtoFile: second}, {Id: 3}}, binary: binary}
	svc := Grpc{protoSaver: store}
	get := func(id string, status int) []byte {
		t.Helper()
		req := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": id})
		w := httptest.NewRecorder()
		svc.ProjectDescriptorSet(w, req)
		if w.Code != status {
			t.Fatalf("project %s status %d body %s", id, w.Code, w.Body)
		}
		if status == 200 && w.Header().Get("Content-Disposition") != `attachment; filename="grpc.dsc"` {
			t.Fatal(w.Header())
		}
		return w.Body.Bytes()
	}
	body := get("7", 200)
	var set descriptorpb.FileDescriptorSet
	if err := proto.Unmarshal(body, &set); err != nil || len(set.File) != 4 {
		t.Fatal(err, set.File)
	}
	all, err := grpcschema.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"/orders.API/Get", "/catalog.API/List", "/demo.v1.API/Echo", "/demo.v1.API/Watch"} {
		if all.Methods[method] == nil {
			t.Fatal(method)
		}
	}
	slices.Reverse(store.records)
	if !bytes.Equal(body, get("7", 200)) {
		t.Fatal("export depends on database order")
	}
	if len(get("8", 204)) != 0 {
		t.Fatal("empty project has content")
	}
	get("0", 400)
	get("9", 500)
	store.records = append(store.records, models.GrpcProto{Id: 4, ProtoFile: first})
	get("7", 409)
	store.records = []models.GrpcProto{{Id: 3}}
	store.binary = []byte("invalid")
	get("7", 500)
}
