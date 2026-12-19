package postgresql

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/services/teams"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func TestTeamAdministration(t *testing.T) {
	s := auditTestStorage(t, 74)
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES('alice','must-never-be-visible','user'),('bob','other','user')`); err != nil {
		t.Fatal(err)
	}
	utils.ConfigureAuth("operator", "test-password", "test-secret-with-at-least-32-bytes")
	t.Cleanup(func() { utils.ConfigureAuth("", "", "") })
	login := httptest.NewRecorder()
	utils.Authenticate(login, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"operator","pwd":"test-password"}`)))
	var credentials utils.AuthResponse
	if err := json.Unmarshal(login.Body.Bytes(), &credentials); err != nil || credentials.AccessToken == "" {
		t.Fatal(login.Code, err)
	}
	r := mux.NewRouter()
	teams.Register(r, s)
	unauthorized := httptest.NewRequest("GET", "/teams", nil)
	unauthorized.Header.Set("role", "admin")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, unauthorized)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
	call := func(method, path, body string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/teams"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+credentials.AccessToken)
		out := httptest.NewRecorder()
		utils.AuthMiddleware(r).ServeHTTP(out, req)
		if out.Code != status || strings.Contains(out.Body.String(), "must-never-be-visible") {
			t.Fatalf("%s %s: %d", method, path, out.Code)
		}
		return out.Body.String()
	}
	for _, bad := range []string{`{"name":" "}`, `{"name":"a","role":"admin"}`, `{"name":"a"}{}`, `{"name":"a\nb"}`} {
		call("POST", "", bad, 400)
	}
	call("POST", "", `{"name":" QA "}`, 201)
	call("POST", "", `{"name":"QA"}`, 409)
	call("PUT", "/1/members/0", "", 400)
	call("PUT", "/1/members/999", "", 404)
	call("PUT", "/1/members/1", "", 204)
	call("PUT", "/1/members/1", "", 204)
	call("PUT", "/1", `{"name":"QA 2"}`, 204)
	directory := call("GET", "", "", 200)
	if !strings.Contains(directory, `"name":"QA 2","members":[1]`) || !strings.Contains(directory, `"username":"alice"`) {
		t.Fatal(directory)
	}
	call("DELETE", "/1/members/1", "", 204)
	call("DELETE", "/1/members/1", "", 404)
	call("PUT", "/1/members/2", "", 204)
	call("DELETE", "/1", "", 204)
	if !strings.Contains(call("GET", "", "", 200), `"teams":[]`) {
		t.Fatal("team still visible")
	}
	var count int
	if err := s.db.Get(&count, "SELECT count(*) FROM team_members"); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
