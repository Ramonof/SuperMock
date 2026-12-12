package grpc

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/grpcschema"
	"github.com/gorilla/mux"
)

func TestMethodDescriptorDownloadUsesTheSelectedProject(t *testing.T) {
	svc := Grpc{protoSaver: testProjectProto{}}
	for _, tc := range []struct {
		project, method string
		status          int
	}{
		{"7", "demo.v1.API.Echo", 200}, {"8", "demo.v1.API.Echo", 404}, {"7", "demo.v1.API.Watch", 400},
	} {
		req := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": tc.project, "method": tc.method})
		w := httptest.NewRecorder()
		svc.MethodDescriptorSet(w, req)
		if w.Code != tc.status {
			t.Fatalf("%v: %d", tc, w.Code)
		}
		if w.Code == 200 {
			if w.Header().Get("Content-Disposition") != `attachment; filename="demo.v1.API.Echo.protoset"` {
				t.Fatal(w.Header())
			}
			schema, err := grpcschema.Parse(w.Body.Bytes())
			if err != nil || schema.Methods["/demo.v1.API/Echo"] == nil {
				t.Fatalf("exported schema: %v", err)
			}
		}
	}
}
