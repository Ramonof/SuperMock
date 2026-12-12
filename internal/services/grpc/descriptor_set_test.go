package grpc

import (
	"SuperStub/internal/grpcschema"
	"bytes"
	"github.com/gorilla/mux"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDescriptorUploadRejectsOversizedBodyBeforeStorage(t *testing.T) {
	req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(make([]byte, grpcschema.MaxBytes+1)))
	res := httptest.NewRecorder()
	new(Grpc).UploadDescriptor(res, mux.SetURLVars(req, map[string]string{"project_id": "3"}))
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("got %d: %s", res.Code, res.Body.String())
	}
}
