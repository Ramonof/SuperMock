package rest

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"testing"

	"SuperStub/internal/domain/models"
)

func TestRequestIdentityAcrossMatchingStateAndResponse(t *testing.T) {
	var stub models.RestStub
	if err := json.Unmarshal([]byte(`{"name":"create","method":"POST","path":"/items","type":"template","response_headers":"{\"X-Item\":\"{{request.id}}\"}","response_body":"{{state request.id}}","request_conditions":{"stateMatchers":[{"key":"{{request.id}}","matcher":{"absent":true}}],"stateOperations":[{"operation":"SET","key":"{{request.id}}","value":"{{request.id}}"}]}}`), &stub); err != nil {
		t.Fatal(err)
	}
	store := &stateTestStore{testStore: &testStore{stubs: []models.RestStub{stub}}}
	srv := New(nil, store, store, store, store)
	validID := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	for range 2 {
		req := httptest.NewRequest("POST", "/projects/1/items", nil)
		req.Header.Set("X-Request-Id", "client supplied")
		w := httptest.NewRecorder()
		srv.ServeStub(w, req)
		id := w.Header().Get("X-Item")
		if w.Code != 200 || !validID.MatchString(id) || w.Body.String() != id || store.state[[2]string{"", id}] != id {
			t.Fatal(w.Code, id, w.Body.String(), store.state)
		}
	}
	if len(store.state) != 2 {
		t.Fatal(store.state)
	}
	req := withRequestIdentity(httptest.NewRequest("GET", "/", nil))
	if a, b := newRequestMetadata(req, "/"), newRequestMetadata(req, "/"); a.id != b.id {
		t.Fatalf("metadata rebuilt for the same request changed identity: %s vs %s", a.id, b.id)
	}
}
