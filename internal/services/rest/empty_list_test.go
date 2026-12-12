package rest

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmptyProjectListsJSONCollection(t *testing.T) {
	store := &testStore{}
	w := httptest.NewRecorder()
	newTestService(store).GetAllRestStubs(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("got %d %s", w.Code, w.Body)
	}
}
