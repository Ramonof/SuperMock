package grpc

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/gorilla/mux"
)

const validationProto = `syntax="proto3";package demo.v1; message Msg {string text=1;} service API {rpc Echo(Msg) returns(Msg);rpc Watch(Msg) returns(stream Msg);}`

type testProjectProto struct {
	ProtoSaver
	err error
}

func (p testProjectProto) GetProtoByNameInProject(_ context.Context, project int, name string) (models.GrpcProto, error) {
	if project != 7 || name != "demo.v1" {
		return models.GrpcProto{}, sql.ErrNoRows
	}
	return models.GrpcProto{ProtoFile: validationProto}, p.err
}
func TestGrpcStubChecksProjectMethodAndOutput(t *testing.T) {
	for _, tc := range []struct {
		method, body    string
		project, status int
		err             error
	}{
		{"demo.v1.API.Echo", `{"text":"ok"}`, 7, 200, nil},
		{"demo.v1.API.Echo", `{"typo":"ok"}`, 7, 400, nil},
		{"demo.v1.API.Echo", `{"text":1}`, 7, 400, nil},
		{"demo.v1.API.Echo", `{}`, 8, 400, nil},
		{"demo.v1.API.Watch", `{}`, 7, 400, nil},
		{"demo.v1.API.Absent", `{}`, 7, 400, nil},
		{"demo.v1.Absent.Echo", `{}`, 7, 400, nil},
		{"Echo", `{}`, 7, 400, nil},
		{"demo.v1.API.Echo", `{}`, 7, 500, errors.New("offline")},
	} {
		svc := Grpc{protoSaver: testProjectProto{err: tc.err}}
		w := httptest.NewRecorder()
		ok := svc.validateStub(w, httptest.NewRequest("POST", "/", nil), models.GrpcStub{Name: "example", ProjectId: tc.project, Path: tc.method, ResponseBody: tc.body})
		if ok != (tc.status == 200) || w.Code != tc.status {
			t.Errorf("%+v: got %d %s", tc, w.Code, w.Body)
		}
	}
}
func TestGrpcCreateAndUpdateRejectInvalidOutputBeforeWrite(t *testing.T) {
	svc := Grpc{protoSaver: testProjectProto{}}
	for _, handler := range []http.HandlerFunc{svc.CreateGrpcStub, svc.UpdateGrpcStub} {
		data, _ := json.Marshal(models.GrpcStub{Name: "test", Path: "demo.v1.API.Echo", ResponseBody: `{"unknown":true}`})
		req := mux.SetURLVars(httptest.NewRequest("POST", "/", strings.NewReader(string(data))), map[string]string{"project_id": "7", "id": "5"})
		w := httptest.NewRecorder()
		handler(w, req)
		if w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}

func TestGrpcStatusValidation(t *testing.T) {
	svc := Grpc{protoSaver: testProjectProto{}}
	for code := -1; code <= 17; code++ {
		stub := models.GrpcStub{ProjectId: 7, Name: "status", Path: "demo.v1.API.Echo", StatusCode: code, StatusReason: "item unavailable"}
		if got := svc.validateStub(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), stub); got != (code >= 1 && code <= 16) {
			t.Fatalf("code %d accepted=%t", code, got)
		}
	}
	for _, reason := range []string{"", "  ", "bad\x00reason"} {
		stub := models.GrpcStub{ProjectId: 7, Name: "status", Path: "demo.v1.API.Echo", StatusCode: 5, StatusReason: reason}
		if svc.validateStub(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), stub) {
			t.Fatal(reason)
		}
	}
}

func TestGrpcResponseTemplateValidation(t *testing.T) {
	svc := Grpc{protoSaver: testProjectProto{}}
	for _, tc := range []struct {
		body  string
		code  int
		valid bool
	}{
		{`{"text":{{jsonPath request.body '$.text'}}}`, 0, true},
		{`{"text":{{#if request.body}}}`, 0, false},
		{`{"missing":1}`, 0, false},
		{`{}`, 5, false},
	} {
		w := httptest.NewRecorder()
		stub := models.GrpcStub{ProjectId: 7, Name: "example", Path: "demo.v1.API.Echo", ResponseTemplate: true, ResponseBody: tc.body, StatusCode: tc.code}
		if ok := svc.validateStub(w, httptest.NewRequest("POST", "/", nil), stub); ok != tc.valid {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body)
		}
	}
}
