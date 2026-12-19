package postgresql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"SuperStub/internal/audit"
	"SuperStub/internal/services/teams"
	"SuperStub/internal/storage"
	"SuperStub/internal/utils"
	"github.com/gorilla/mux"
)

func TestTeamAdministration(t *testing.T) {
	s := auditTestStorage(t, 100)
	if _, err := s.db.Exec(`INSERT INTO users(username,password_hash,role) VALUES('alice','must-never-be-visible','admin'),('bob','other','user')`); err != nil {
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
	call("GET", "/404", "", 404)
	call("GET", "/404/members", "", 404)
	call("POST", "", `{"name":"x","team":{"name":"y"}}`, 400)
	call("POST", "", `{"team":{"name":"QA","extra":1}}`, 400)
	call("POST", "/1/members", `{"member":{"memberId":"1","permissionFriendlyId":"root"}}`, 400)
	if team := call("GET", "/1", "", 200); !strings.Contains(team, `"id":"1"`) || !strings.Contains(team, `"members":"/api/v1/teams/1/members"`) {
		t.Fatal(team)
	}
	if roster := call("GET", "/1/members", "", 200); !strings.Contains(roster, `"permissionFriendlyId":"team_admin"`) || strings.Contains(roster, "email") {
		t.Fatal(roster)
	}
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
	if roster := call("GET", "/1/members", "", 200); strings.TrimSpace(roster) != `{"members":[]}` {
		t.Fatal(roster)
	}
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

func TestTeamCreatorAndDelegatedAdministrators(t *testing.T) {
	s := auditTestStorage(t, 100)
	ctx := audit.WithActor(context.Background(), "alice")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.db.Exec(`INSERT INTO users(id,username,password_hash,role) VALUES
    (1,'alice','private','user'),(2,'bob','private','user'),(3,'admin','private','admin')`)
	must(err)
	if _, err = s.CreateManagedTeam(ctx, 444, "empty"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	team, err := s.CreateManagedTeam(ctx, 1, "QA")
	must(err)
	foreign, err := s.CreateManagedTeam(ctx, 3, "Other")
	must(err)
	directory := func(actor int, global, canManage bool) {
		t.Helper()
		d, err := s.TeamDirectory(ctx, actor, global)
		must(err)
		if len(d.Teams) != 2 || d.Teams[1].ID != team.ID || d.Teams[1].CanManage != canManage || d.Teams[0].CanManage != global {
			t.Fatal(d)
		}
	}
	directory(1, false, true)
	directory(2, false, false)
	directory(3, true, true)
	must(s.ChangeTeamMember(ctx, 1, team.ID, 2, "member"))
	must(s.ChangeTeamMember(ctx, 1, team.ID, 2, "member"))
	for _, err := range []error{s.DeleteManagedTeam(ctx, 2, team.ID), s.ChangeTeamMember(ctx, 2, team.ID, 2, "admin"),
		s.RenameManagedTeam(ctx, 2, team.ID, "stolen"), s.ChangeTeamMember(ctx, 1, foreign.ID, 1, "admin")} {
		if !errors.Is(err, storage.ErrNotTeamAdmin) {
			t.Fatal("unauthorized write", err)
		}
	}
	must(s.ChangeTeamMember(ctx, 1, team.ID, 2, "admin"))
	must(s.ChangeTeamMember(ctx, 1, team.ID, 2, "add"))
	directory(2, false, true)
	must(s.RenameManagedTeam(ctx, 2, team.ID, "QA renamed"))
	must(s.ChangeTeamMember(ctx, 3, team.ID, 2, "member"))
	directory(2, false, false)
	if err = s.DeleteManagedTeam(ctx, 2, team.ID); !errors.Is(err, storage.ErrNotTeamAdmin) {
		t.Fatal(err)
	}
	var actions []string
	must(s.db.Select(&actions, `SELECT e.action||'/'||d.permission FROM workspace_audit_events e JOIN audit_grant_details d ON e.id=d.event_id
        WHERE e.entity_type='TEAM' AND d.subject_id='2' ORDER BY e.id`))
	if strings.Join(actions, ",") != "ACL_GRANT/member,ACL_REVOKE/member,ACL_GRANT/admin,ACL_REVOKE/admin,ACL_GRANT/member" {
		t.Fatal(actions)
	}
	must(s.DeleteManagedTeam(ctx, 3, team.ID))
}

func TestOrganisationTeamDirectory(t *testing.T) {
	s := auditTestStorage(t, 100)
	ctx := context.Background()
	if _, err := s.db.Exec(`INSERT INTO teams(name) VALUES('Cloud Test B'),('cloud test A'),('x%_'),('Other')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q             string
		offset, total int
		name          string
	}{
		{"CLOUD TEST", 0, 2, "cloud test A"}, {"Cloud test", 1, 2, "Cloud Test B"}, {"CLOUD", 3, 2, ""}, {"%_", 0, 1, "x%_"}, {"missing", 0, 0, ""},
	} {
		got, total, err := s.TeamPage(ctx, tc.q, 1, tc.offset)
		if err != nil || total != tc.total || tc.name == "" && len(got) != 0 || tc.name != "" && (len(got) != 1 || got[0].Name != tc.name) {
			t.Fatal(tc, got, total, err)
		}
	}
}
