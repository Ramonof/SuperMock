package rest

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestJournalRejectsInvalidFilters(t *testing.T) {
	service := newTestService(&testStore{})
	for _, query := range []string{
		"limit=0", "limit=501", "status=99", "status=600", "status=two",
		"matched=no", "matched=true&matched=false", "method=", "path=relative",
		"view=approximate", "path=%xx", "unknown=1",
	} {
		t.Run(query, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/stub-requests?"+query, nil)
			rec := httptest.NewRecorder()
			service.GetRestRequestLogs(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, body %q", rec.Code, rec.Body.String())
			}
		})
	}
}
