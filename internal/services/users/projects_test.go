package users

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"SuperStub/internal/domain/models"
)

type directoryStore struct {
	Store
	target int
	filter models.UserProjectFilter
}

func (s *directoryStore) UserProjects(_ context.Context, user int, filter models.UserProjectFilter) ([]models.AccessibleProject, int, error) {
	s.target, s.filter = user, filter
	return []models.AccessibleProject{{ID: 11, Protocols: []string{"http", "grpc"}}}, 3, nil
}

func TestProjectDirectoryProtocolAndRole(t *testing.T) {
	store := &directoryStore{}
	request := func(q string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		New(store).projects(w, httptest.NewRequest("GET", "/users/self/apis?"+q, nil), 7)
		if w.Code != want {
			t.Fatalf("%s: %d %s", q, w.Code, w.Body)
		}
		return w
	}
	for _, q := range []string{"protocol=smtp", "protocol=http&protocol=grpc", "role=owner", "role=read&role=admin"} {
		request(q, 400)
	}
	if store.target != 0 {
		t.Fatal("invalid filter reached storage")
	}
	w := request("protocol=grpc&role=write&q=test&limit=1&page=2", 200)
	if store.target != 7 || store.filter != (models.UserProjectFilter{Protocol: "grpc", Role: "write", Name: "test", Limit: 1, Offset: 1}) {
		t.Fatal(store.target, store.filter)
	}
	var response struct {
		MockAPIs []struct{ Protocols []string }
		Links    map[string]string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.MockAPIs) != 1 || len(response.MockAPIs[0].Protocols) != 2 ||
		response.Links["next"] != "/users/self/apis?limit=1&page=3&protocol=grpc&q=test&role=write" {
		t.Fatal(err, w.Body)
	}
}
