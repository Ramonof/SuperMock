package rest

import (
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestServeStoredJSONVerbatim(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"estimate":1e4096, "count":123456789012345678901234567890}`, 201},
		{`{"estimate":1e}`, 500},
	} {
		stub := models.RestStub{ID: 1, Name: "Estimate", Method: "GET", Path: "/estimate", Type: "json", ResponseBody: tc.body, ResponseStatus: 201}
		service := newTestService(&testStore{stubs: []models.RestStub{stub}})
		out := httptest.NewRecorder()
		service.ServeStub(out, httptest.NewRequest("GET", "/projects/1/estimate", nil))
		if out.Code != tc.status || tc.status == 201 && (out.Body.String() != tc.body || out.Header().Get("Content-Type") != "application/json") {
			t.Fatalf("response to %s: %d %q", tc.body, out.Code, out.Body.String())
		}
	}
}
