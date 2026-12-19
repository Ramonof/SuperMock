package utils

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
)

func TestProjectRoleEnforcement(t *testing.T) {
	for _, tc := range []struct {
		role, method string
		search       bool
		want         int
	}{
		{"read", "GET", false, 204},
		{"read", "POST", true, 204},
		{"read", "POST", false, 403},
		{"read", "DELETE", true, 403},
		{"read", "PUT", false, 403},
		{"write", "POST", false, 204},
		{"admin", "DELETE", false, 204},
		{"unknown", "GET", false, 403},
		{"", "GET", false, 403},
	} {
		r := mux.SetURLVars(httptest.NewRequest(tc.method, "/", nil), map[string]string{"project_id": "12"})
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, Principal{UserID: 7, Role: "user"}))
		w := httptest.NewRecorder()
		guard := ProjectAccess
		if tc.search {
			guard = ProjectReadAccess
		}
		guard(projectAccess{12: tc.role}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := ProjectRoleFromContext(r.Context()); got != tc.role {
				t.Fatalf("role %q, want %q", got, tc.role)
			}
			w.WriteHeader(204)
		})).ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("%+v returned %d", tc, w.Code)
		}
	}
}
