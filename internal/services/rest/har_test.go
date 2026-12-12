package rest

import (
	"github.com/gorilla/mux"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImportHAR(t *testing.T) {
	entry := `{"request":{"method":"GET","url":"https://example.test/photo?size=2"},"response":{"status":201,"content":{"encoding":"base64","mimeType":"image/png","text":"aGk="}}}`
	for _, tc := range []struct {
		name, entries string
		status        int
	}{
		{"binary", entry, 200}, {"duplicate", entry + "," + entry, 409}, {"invalid second entry", entry + ",{}", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &testStore{}
			req := httptest.NewRequest("POST", "/", strings.NewReader(`{"log":{"entries":[`+tc.entries+`]}}`))
			req = mux.SetURLVars(req, map[string]string{"project_id": "9"})
			w := httptest.NewRecorder()
			newTestService(store).ImportHAR(w, req)
			if w.Code != tc.status {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status != 200 {
				if store.batchCalls != 0 {
					t.Fatal("partial import")
				}
				return
			}
			if len(store.saved) != 1 {
				t.Fatal(store.saved)
			}
			s := store.saved[0]
			if s.ProjectId != 9 || s.Path != "/photo" || s.QueryParams != `{"size":"2"}` || s.ResponseStatus != 201 || s.Type != "base64" || s.ResponseBody != "aGk=" {
				t.Fatal(s)
			}
		})
	}
}
