package rest

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
	"google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
)

func TestWireGRPCFormatAndValidation(t *testing.T) {
	desc, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{protodesc.ToFileDescriptorProto(grpc_health_v1.File_grpc_health_v1_health_proto)}})
	if err != nil {
		t.Fatal(err)
	}
	stub := models.GrpcStub{Name: "ok", Path: "grpc.health.v1.Health.Check", ResponseBody: `{"status":"SERVING"}`}
	rpc := &models.WireGRPC{Descriptor: desc, Stubs: []models.GrpcStub{stub}, IfMatch: `"base"`}
	submit := func(media, tag, httpBody string, want int) {
		t.Helper()
		data, err := json.Marshal(models.WireProjectUpload{HTTP: json.RawMessage(httpBody), GRPC: rpc})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("PUT", "/", bytes.NewReader(data))
		req.Header.Set("If-Match", tag)
		req.Header.Set("Content-Type", media)
		out := httptest.NewRecorder()
		_, docs, ok := readWireUpload(out, req, 12)
		if out.Code != want || ok != (want == 200) {
			t.Fatal(out.Code, out.Body.String(), want)
		}
		if ok && (docs.GRPCOnly != (httpBody == "") || docs.GRPC == nil) {
			t.Fatal(docs)
		}
	}
	submit("application/json", rpc.IfMatch, "", 400)
	submit(models.WireProjectMediaType, "", "", 428)
	submit(models.WireProjectMediaType, rpc.IfMatch, "", 200)
	submit(models.WireProjectMediaType, `"http"`, `{"mappings":[]}`, 200)
	submit(models.WireProjectMediaType, `"http"`, `null`, 400)
	rpc.Stubs[0].ResponseBody = `{"status":"INVALID"}`
	submit(models.WireProjectMediaType, rpc.IfMatch, "", 400)
	rpc.Stubs[0].ResponseBody = "{{#if"
	rpc.Stubs[0].ResponseTemplate = true
	submit(models.WireProjectMediaType, rpc.IfMatch, "", 400)
	rpc.Stubs = nil
	submit(models.WireProjectMediaType, rpc.IfMatch, "", 400)
}
