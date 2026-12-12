package grpc

import (
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequesterValidatesBeforeDial(t *testing.T) {
	service := Grpc{protoSaver: testProjectProto{}}
	for _, tc := range []struct {
		project, request string
		want             int
	}{
		{"7", `{"method":"demo.v1.API.Echo","body":{"unknown":2}}`, 400},
		{"7", `{"method":"demo.v1.API.Echo","metadata":{"X-Project-Id":["8"]}}`, 400},
		{"7", `{"method":"demo.v1.API.Echo","metadata":{"grpc-timeout":["8S"]}}`, 400},
		{"7", `{"method":"demo.v1.API.Watch"}`, 400},
		{"7", `{"method":"demo.v1.API.Unknown"}`, 404},
		{"8", `{"method":"demo.v1.API.Echo"}`, 404},
		{"7", `{} {}`, 400},
	} {
		req := httptest.NewRequest("POST", "/", strings.NewReader(tc.request))
		res := httptest.NewRecorder()
		service.Requester(0)(res, mux.SetURLVars(req, map[string]string{"project_id": tc.project}))
		if res.Code != tc.want {
			t.Errorf("%s project %s: %d %s", tc.request, tc.project, res.Code, res.Body.String())
		}
	}
}

func TestRequesterCarriesProjectAndUserMetadata(t *testing.T) {
	md, err := callMetadata(7, map[string][]string{"Order-ID": {"a", "b"}, "trace-bin": {"AAE="}})
	if err != nil || strings.Join(md.Get("order-id"), ",") != "a,b" || strings.Join(md.Get("x-project-id"), ",") != "7" || strings.Join(md.Get("trace-bin"), ",") != "\x00\x01" {
		t.Fatal(md, err)
	}
	for _, headers := range []map[string][]string{{"x-bin": {"?"}}, {"x": {"a\nb"}}, {":authority": {"other"}}} {
		if _, err := callMetadata(7, headers); err == nil {
			t.Errorf("invalid metadata accepted: %v", headers)
		}
	}
}
