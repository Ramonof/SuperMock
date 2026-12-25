package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage/postgresql"
	"SuperStub/internal/utils"
	"SuperStub/migrations"
	"github.com/gorilla/mux"
	"github.com/lib/pq"
	"google.golang.org/grpc/metadata"
)

type mockAPIInfo struct {
	BaseURL string         `json:"baseUrl"`
	Links   map[string]any `json:"links"`
}

func TestPersonalWorkspaceRoutes(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL for PostgreSQL integration")
	}
	t.Setenv("SUPERMOCK_MOCK_DOMAIN", "mock.localhost")
	t.Setenv("SUPERMOCK_MOCK_HOSTS", "edge=https://edge.localhost:9443")
	t.Setenv("SUPERMOCK_MOCK_ORIGIN", "http://localhost:9090")
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(dsn, "://") {
		parsed, err := pq.ParseURL(dsn)
		must(err)
		dsn = parsed
	}
	schema := fmt.Sprintf("workspace_http_%d", time.Now().UnixNano())
	dsn += " search_path=" + schema
	db, err := sql.Open("postgres", dsn)
	must(err)
	defer db.Close()
	_, err = db.Exec("CREATE SCHEMA " + schema)
	must(err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	tx, err := db.Begin()
	must(err)
	defer tx.Rollback()
	must(migrations.InitializeWorkspace(ctx, tx))
	// These route tests expect consecutive requests to arrive in order. PostgreSQL
	// now() is wall time, which can step backwards between transactions in a VM.
	// Advance only this schema's clock and stay in the current UTC usage period.
	_, err = tx.Exec(`CREATE SEQUENCE journal_test_tick;
 ALTER TABLE rest_request_logs ALTER COLUMN created_at SET DEFAULT
   (date_trunc('month', now(), 'UTC') + nextval('journal_test_tick') * interval '1 millisecond')`)
	must(err)
	directory, err := os.ReadFile("../migrations/103_workspace_directory.up.sql")
	must(err)
	_, err = tx.Exec(string(directory))
	must(err)
	must(tx.Commit())
	root, err := postgresql.New(dsn)
	must(err)
	defer root.Close()
	utils.ConfigureIdentityAuth("test-secret", root.EnableWorkspaces(dsn))
	defer utils.ConfigureAuth("", "", "")
	manager, err := root.CreateUser(ctx, "owner", "local-password", "admin")
	must(err)
	member, err := root.CreateUser(ctx, "peer", "local-password", "user")
	must(err)
	original, err := root.CreateMockAPI(ctx, models.MockAPI{Name: "Shared", Hostname: "team"}, manager.ID)
	must(err)
	must(root.AddProjectMember(ctx, original.ID, member.ID))
	router := newWorkspaceHTTP(mux.NewRouter(), root, 0)
	call := workspaceTestCall(t, router)
	login := func(name string) string {
		t.Helper()
		rec := httptest.NewRecorder()
		utils.Authenticate(rec, httptest.NewRequest("POST", "/", strings.NewReader(`{"user":"`+name+`","pwd":"local-password"}`)))
		if rec.Code != 200 {
			t.Fatal(rec.Code, rec.Body.String())
		}
		return strings.TrimPrefix(rec.Header().Get("Authorization"), "Bearer ")
	}
	admin, old := login("owner"), login("peer")
	must(root.SetProjectRole(ctx, original.ID, "user", member.ID, "read"))
	t.Run("ProjectManagement", func(t *testing.T) {
		call := workspaceTestCall(t, router)
		entry, err := root.CreateMockAPI(ctx, models.MockAPI{Name: "To rename", Hostname: "rename"}, manager.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = root.SetProjectRole(ctx, entry.ID, "user", member.ID, "write"); err != nil {
			t.Fatal(err)
		}
		url := "/api/v1/projects/" + strconv.Itoa(entry.ID)
		for _, verb := range []string{"PUT", "DELETE"} {
			call(verb, url, "", "{}", 401)
			call(verb, url, old, `{"name":"forbidden"}`, 403)
		}
		for _, body := range []string{`{"name":" "}`, `{"name":"bad"}{}`, `{}`} {
			call("PUT", url, admin, body, 400)
		}
		call("PUT", url, admin, `{"name":"Shared"}`, 409)
		body := call("PUT", url, admin, fmt.Sprintf(`{"id":%d,"name":" Renamed "}`, original.ID), 200)
		var got models.Project
		if json.Unmarshal([]byte(body), &got) != nil || got.ID != entry.ID || got.Name != "Renamed" || !got.CreatedAt.Equal(entry.CreatedDate) {
			t.Fatal(body)
		}
		if other, err := root.MockAPI(ctx, original.ID); err != nil || other.Name != "Shared" {
			t.Fatal(other, err)
		}
		if id, err := root.MockProjectID(ctx, "rename"); err != nil || id != entry.ID {
			t.Fatal(id, err)
		}
		call("DELETE", url, admin, "", 204)
		call("DELETE", url, admin, "", 404)
		call("PUT", url, admin, `{"name":"missing"}`, 404)
		if _, err = root.MockProjectID(ctx, "rename"); err != sql.ErrNoRows {
			t.Fatal(err)
		}
	})
	t.Run("MockAPIUpdate", func(t *testing.T) {
		call := workspaceTestCall(t, router)
		p, err := root.CreateMockAPI(ctx, models.MockAPI{Name: "Before", Hostname: "before"}, manager.ID)
		if err != nil {
			t.Fatal(err)
		}
		path := "/api/v1/mock-apis/" + strconv.Itoa(p.ID)
		const change = `{"mockApi":{"name":"After","hostname":"AFTER"}}`
		call("PUT", path, "", change, 401)
		call("PUT", "/api/v1/mock-apis/2147483647", admin, change, 404)
		call("POST", path+"/mappings", admin, `{"request":{"method":"GET","url":"/probe"},"response":{"status":202,"body":"served"}}`, 201)
		for _, role := range []string{"read", "write", "admin"} {
			if err = root.SetProjectRole(ctx, p.ID, "user", member.ID, role); err != nil {
				t.Fatal(err)
			}
			if got := call("GET", path, old, "", 200); !strings.Contains(got, `"role":"`+role+`"`) {
				t.Fatal(got)
			}
			if role != "admin" {
				call("PUT", path, old, change, 403)
				call("PUT", path+"/host", old, `{"mockHost":"edge"}`, 403)
			}
		}
		before := call("GET", path, old, "", 200)
		call("PUT", path, admin, `{"mockApi":{"name":"Shared","hostname":"free"}}`, 409)
		call("PUT", path, old, `{"mockApi":{"name":"Other","hostname":"team"}}`, 409)
		if got := call("GET", path, old, "", 200); got != before {
			t.Fatal(got)
		}
		call("GET", "http://before.mock.localhost/probe", "", "", 202)
		if list := call("GET", "/api/v1/organisations/self/mock-hosts", admin, "", 200); !strings.Contains(list, `"id":"edge"`) {
			t.Fatal(list)
		}
		call("GET", "/api/v1/mock-hosts/edge", old, "", 200)
		call("GET", "/api/v1/mock-hosts/missing", admin, "", 404)
		call("PUT", path+"/host", old, `{"mockHost":"missing"}`, 422)
		call("PUT", path+"/host", old, `{"mockHost":"edge"}`, 200)
		call("GET", "http://before.mock.localhost/probe", "", "", 404)
		call("GET", "https://before.edge.localhost/probe", "", "", 202)
		call("GET", "https://edge.localhost/api/v1/projects", admin, "", 404)
		call("PUT", path+"/host", admin, `{"mockHost":"default"}`, 200)
		call("GET", "https://before.edge.localhost/probe", "", "", 404)
		after := call("PUT", path, old, change, 200)
		if !strings.Contains(after, `"name":"After"`) || !strings.Contains(after, `"host":"after.mock.localhost"`) || call("GET", path, admin, "", 200) != after {
			t.Fatal(after)
		}
		call("GET", "http://before.mock.localhost/probe", "", "", 404)
		var result struct{ MockAPI mockAPIInfo }
		if err := json.Unmarshal([]byte(after), &result); err != nil {
			t.Fatal(err)
		}
		info := result.MockAPI
		if info.BaseURL != "http://after.mock.localhost:9090" || info.Links["self"] != path || info.Links["imports"] != path+"/imports" {
			t.Fatal(info)
		}
		for _, name := range []string{"mappings", "scenarios", "requests"} {
			if info.Links[name] != path+"/"+name {
				t.Fatal(info)
			}
			call("GET", info.Links[name].(string), old, "", 200)
		}
		call("GET", info.BaseURL+"/probe", "", "", 202)
		call("PUT", path, admin, `{"mockApi":{"hostname":""}}`, 200)
		call("GET", "http://after.mock.localhost/probe", "", "", 404)
		call("PUT", path, admin, `{"mockApi":{"hostname":"before"}}`, 200)
		call("GET", "http://before.mock.localhost/probe", "", "", 202)
		call("DELETE", path, old, "", 204)
	})
	t.Run("RunnerPull", func(t *testing.T) {
		project, err := root.CreateMockAPI(ctx, models.MockAPI{Name: "Runner export", Hostname: "runner-export"}, manager.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = root.SetProjectRole(ctx, project.ID, "user", member.ID, "read"); err != nil {
			t.Fatal(err)
		}
		checkRunnerDelivery(t, router, workspaceTestCall(t, router), admin, old, strconv.Itoa(project.ID))
	})
	t.Run("MountebankCORS", func(t *testing.T) {
		project, err := root.CreateMockAPI(ctx, models.MockAPI{Name: "Imported CORS", Hostname: "mb-cors"}, manager.ID)
		must(err)
		checkMountebankCORS(t, router, admin, strconv.Itoa(project.ID))
	})
	t.Run("WireRecording", func(t *testing.T) {
		checkWireRecording(t, root, admin, old, manager.ID, member.ID)
	})
	t.Run("RecordingStatus", func(t *testing.T) {
		checkRecordingStatus(t, root, workspaceTestCall(t, router), admin, old, original.ID)
	})
	checkMappingRead(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingCreate(t, call, admin, old, strconv.Itoa(original.ID))
	checkTemporaryMapping(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingUpdate(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingDelete(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingRemoval(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingClear(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingImport(t, call, admin, old, strconv.Itoa(original.ID))
	t.Run("ImportJobs", func(t *testing.T) {
		checkImportJobs(t, router, workspaceTestCall(t, router), admin, old, strconv.Itoa(original.ID))
	})
	checkTemporaryImport(t, call, admin, old, strconv.Itoa(original.ID))
	checkTemporaryTransfer(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingReset(t, call, admin, old, strconv.Itoa(original.ID))
	checkMappingSave(t, call, admin, old, strconv.Itoa(original.ID))
	checkTemporaryContract(t, call, admin, old, strconv.Itoa(original.ID))
	checkWireSettings(t, call, admin, old, strconv.Itoa(original.ID))
	checkOIDCPortal(t, root, call, admin, member, original.ID)
	checkWireState(t, call, admin, old, strconv.Itoa(original.ID))
	t.Run("OperationCatalog", func(t *testing.T) {
		checkOperationCatalog(t, workspaceTestCall(t, router), admin, old)
	})
	checkWireJournal(t, call, admin, old, strconv.Itoa(original.ID))
	checkMetadataRead(t, call, admin, old, strconv.Itoa(original.ID))
	must(root.SetProjectRole(ctx, original.ID, "user", member.ID, "write"))
	checkCatalogue(t, call, admin, old, "shared-template")
	t.Run("OIDCProvider", func(t *testing.T) { checkOIDCProjects(t, call, old, router) })
	t.Run("SAMLProvider", func(t *testing.T) { checkSAMLProject(t, call, old) })
	checkProviderProjects(t, call, old, router)
	checkStripeProjects(t, call, old, router)
	checkTemplateProject(t, call, admin, old)
	checkTemplateVersion(t, router, old)
	const base = "/api/v1"
	shared := base + "/mock-apis/" + strconv.Itoa(original.ID)
	call("GET", shared, old, "", 200)
	const usagePath = "/api/v1/subscriptions/self/usage"
	call("GET", usagePath, "", "", 401)
	call("GET", usagePath, old, "", 403)
	readUsage := func(token string) models.WorkspaceUsage {
		t.Helper()
		var result struct{ Usage models.WorkspaceUsage }
		raw := call("GET", usagePath, token, "", 200)
		if err := json.Unmarshal([]byte(raw), &result); err != nil || result.Usage.ID == "" || !strings.Contains(raw, `"seatLimit":null`) {
			t.Fatal(raw, err)
		}
		return result.Usage
	}
	sharedUsage := readUsage(admin)
	if sharedUsage.OrganisationMemberCount < 2 || sharedUsage.StubCalledCount == 0 || sharedUsage.ExportCalledCount == 0 {
		t.Fatal(sharedUsage)
	}
	call("GET", "/api/v1/subscriptions/"+sharedUsage.ID+"/usage", admin, "", 200)
	call("GET", usagePath+"?from=now", admin, "", 400)
	oldKey, digest, err := utils.NewAPIToken()
	must(err)
	_, err = root.RotateAPIToken(ctx, member.ID, 0, 0, digest)
	must(err)
	call("GET", shared, oldKey, "", 200)
	call("DELETE", base+"/organisations/self/members/"+strconv.Itoa(member.ID), admin, "", 204)
	private, err := root.WorkspaceForAccount(ctx, member.ID)
	must(err)
	if !strings.HasPrefix(private, "sm_personal_") {
		t.Fatal("missing private schema")
	}
	defer db.Exec("DROP SCHEMA " + pq.QuoteIdentifier(private) + " CASCADE")
	call("GET", shared, old, "", 401)
	call("GET", shared, oldKey, "", 401)
	fresh := login("peer")
	if empty := readUsage(fresh); empty.StubCalledCount != 0 || empty.ExportCalledCount != 0 || empty.ID == sharedUsage.ID {
		t.Fatal("new workspace inherited usage", empty)
	}
	checkCatalogue(t, call, fresh, fresh, "private-template")
	t.Run("PersonalSAML", func(t *testing.T) { checkSAMLProject(t, call, fresh) })
	checkProviderProjects(t, call, fresh, router)
	checkStripeProjects(t, call, fresh, router)
	// The catalogue tests exercise and delete temporary projects. Their calls
	// remain in the monthly counters, but not in the inventory.
	prior := readUsage(fresh)
	if prior.StubCalledCount == 0 || prior.TotalMockAPICount != 0 {
		t.Fatal(prior)
	}
	call("GET", catalogueAPI+"/shared-template", fresh, "", 404)
	call("GET", catalogueAPI+"/private-template", admin, "", 404)
	call("GET", shared, fresh, "", 403)
	call("GET", shared, admin, "", 200)
	call("GET", base+"/users", fresh, "", 403)
	if body := call("GET", base+"/projects", fresh, "", 200); strings.TrimSpace(body) != "[]" {
		t.Fatal(body)
	}
	data := call("POST", base+"/mock-apis", fresh, `{"mockApi":{"name":"Shared","hostname":"mine","description":"Первый макет"}}`, 201)
	var created struct {
		MockAPI struct {
			ID string `json:"id"`
		} `json:"mockApi"`
	}
	must(json.Unmarshal([]byte(data), &created))
	id := created.MockAPI.ID
	call("PUT", base+"/mock-apis/"+id, fresh, `{"mockApi":{"name":"Rejected","hostname":"team","description":"rejected"}}`, 409)
	if got := call("GET", base+"/mock-apis/"+id, fresh, "", 200); got != data {
		t.Fatal(got)
	}
	t.Run("MockAPIDescription", func(t *testing.T) {
		call := workspaceTestCall(t, router)
		path := base + "/mock-apis/" + id
		read := func(raw string) models.MockAPI {
			t.Helper()
			var result struct{ MockAPI models.MockAPI }
			if err := json.Unmarshal([]byte(raw), &result); err != nil || result.MockAPI.CreatedDate.IsZero() || result.MockAPI.Hostname != "mine" {
				t.Fatal(raw, err)
			}
			return result.MockAPI
		}
		if !strings.Contains(data, `"baseUrl":"http://mine.mock.localhost:9090"`) {
			t.Fatal(data)
		}
		initial := read(data)
		if initial.Description != "Первый макет" {
			t.Fatal(initial)
		}
		updated := read(call("PUT", path, fresh, `{"mockApi":{"description":"Line 1\nLine 2"}}`, 200))
		if updated.Description != "Line 1\nLine 2" || !updated.CreatedDate.Equal(initial.CreatedDate) || updated.Name != initial.Name {
			t.Fatal(updated)
		}
		if next := read(call("PUT", path, fresh, `{"mockApi":{"hostname":"mine"}}`, 200)); next != updated {
			t.Fatal(next)
		}
		if next := read(call("GET", path, fresh, "", 200)); next != updated {
			t.Fatal(next)
		}
		if cleared := read(call("PUT", path, fresh, `{"mockApi":{"description":""}}`, 200)); cleared.Description != "" {
			t.Fatal(cleared)
		}
	})
	call("GET", base+"/mock-apis/"+id, admin, "", 404)
	call("GET", base+"/mock-apis/"+id, fresh, "", 200)
	stub := `{"name":"hello","request":{"method":"GET","urlPath":"/hello"},"response":{"body":"private reply"}}`
	call("POST", base+"/projects/"+id+"/wiremock/recordings?duplicatePolicy=overwrite", fresh, stub, 200)
	call("POST", base+"/projects/"+id+"/wiremock", fresh, `{"name":"private tag","metadata":{"team":"personal"},"request":{"method":"GET","urlPath":"/private-tag"},"response":{"body":"private"}}`, 200)
	if page := call("GET", base+"/mock-apis/"+id+"/mappings?limit=1", fresh, "", 200); !strings.Contains(page, `"total":2`) || !strings.Contains(page, `"uuid"`) {
		t.Fatal(page)
	}
	call("GET", base+"/mock-apis/"+id+"/mappings", admin, "", 404)
	if found := call("POST", base+"/mock-apis/"+id+"/mappings/find-by-metadata", fresh, `{"matchesJsonPath":{"expression":"$.team","equalTo":"personal"}}`, 200); !strings.Contains(found, `"total":1`) {
		t.Fatal(found)
	}
	for _, path := range []string{"/projects/" + id + "/hello", "http://mine.mock.localhost/hello"} {
		if body := call("GET", path, "", "", 200); body != "private reply" {
			t.Fatal(body)
		}
	}
	call("GET", "http://team.mock.localhost/hello", "", "", 404)
	personalUsage := readUsage(fresh)
	if personalUsage.ID == sharedUsage.ID || personalUsage.TotalMockAPICount != 1 || personalUsage.OrganisationMemberCount != 1 || personalUsage.StubCalledCount != prior.StubCalledCount+2 || personalUsage.ExportCalledCount != prior.ExportCalledCount+1 {
		t.Fatal(sharedUsage, personalUsage)
	}
	call("GET", "/api/v1/subscriptions/"+sharedUsage.ID+"/usage", fresh, "", 404)
	call("GET", "/api/v1/subscriptions/"+personalUsage.ID+"/usage", admin, "", 404)
	call("GET", base+"/projects/"+id+"/wiremock", fresh, "", 200)
	if got := readUsage(fresh); got.ExportCalledCount != prior.ExportCalledCount+2 {
		t.Fatal(got)
	}
	if got := readUsage(admin); got.ExportCalledCount != sharedUsage.ExportCalledCount || got.StubCalledCount != sharedUsage.StubCalledCount {
		t.Fatal("personal counters leaked", sharedUsage, got)
	}
	call("GET", "http://mine.mock.localhost/api/v1/projects", admin, "", 404)
	personalHost := base + "/mock-apis/" + id + "/host"
	call("PUT", personalHost, admin, `{"mockHost":"edge"}`, 404)
	call("PUT", personalHost, fresh, `{"mockHost":"edge"}`, 200)
	if data := call("GET", base+"/mock-apis/"+id, fresh, "", 200); !strings.Contains(data, `"baseUrl":"https://mine.edge.localhost:9443"`) {
		t.Fatal(data)
	}
	call("GET", "/projects/"+id+"/hello", "", "", 404)
	call("GET", "http://mine.mock.localhost/hello", "", "", 404)
	call("GET", "https://mine.edge.localhost/hello", "", "", 200)
	call("GET", "https://edge.localhost/projects/"+id+"/hello", "", "", 200)
	call("PUT", personalHost, fresh, `{"mockHost":"default"}`, 200)
	call("GET", "http://mine.mock.localhost/hello", "", "", 200)
	grpcCtx := metadata.NewIncomingContext(ctx, metadata.Pairs("x-project-id", id))
	child, err := grpcWorkspace(grpcCtx, root)
	must(err)
	key, digest, err := utils.NewAPIToken()
	must(err)
	_, err = child.RotateAPIToken(ctx, member.ID, 0, 0, digest)
	must(err)
	call("GET", base+"/mock-apis/"+id, key, "", 200)
	call("GET", shared, key, "", 403)
	if got, err := grpcWorkspace(ctx, root); err != nil || got != root {
		t.Fatal(err)
	}
	if _, err = grpcWorkspace(metadata.NewIncomingContext(ctx, metadata.Pairs("x-project-id", "90001")), root); err == nil {
		t.Fatal("unknown project reached primary workspace")
	}
	t.Run("DemoOrderLifecycle", func(t *testing.T) {
		seed, err := os.ReadFile("../seeds/demo.sql")
		if err != nil {
			t.Fatal(err)
		}
		probe := workspaceTestCall(t, router)
		// A personal workspace can reserve the label outside the shared mock_hostnames table.
		personalAPI := "/api/v1/mock-apis/" + id
		probe("PUT", personalAPI, fresh, `{"mockApi":{"hostname":"demo"}}`, 200)
		if _, err = db.Exec(string(seed)); err != nil {
			t.Fatal(err)
		}
		if got := probe("GET", "http://demo.mock.localhost/hello", "", "", 200); got != "private reply" {
			t.Fatal(got)
		}
		probe("PUT", personalAPI, fresh, `{"mockApi":{"hostname":"mine"}}`, 200)
		for range 2 {
			if _, err = db.Exec(string(seed)); err != nil {
				t.Fatal(err)
			}
		}
		var demoID int
		if err = db.QueryRow("SELECT id FROM projects WHERE name='SuperMock Demo'").Scan(&demoID); err != nil {
			t.Fatal(err)
		}
		prefix := "/projects/" + strconv.Itoa(demoID) + "/demo"
		const host = "http://demo.mock.localhost:9090/demo"
		if got := probe("GET", host+"/health", "", "", 200); got != "SuperMock demo is running" {
			t.Fatal(got)
		}
		if got := probe("GET", "/api/v1/mock-apis/"+strconv.Itoa(demoID), admin, "", 200); !strings.Contains(got, `"baseUrl":"http://demo.mock.localhost:9090"`) {
			t.Fatal(got)
		}
		if !strings.Contains(probe("GET", prefix, "", "", 200), "/sandboxes") {
			t.Fatal("missing directory")
		}
		for _, step := range []struct {
			method, id, status string
			code               int
		}{
			{"GET", "42", "pending", 200}, {"POST", "42", "confirmed", 201}, {"GET", "42", "confirmed", 200},
			{"GET", "43", "pending", 200}, {"DELETE", "42", "pending", 200}, {"GET", "42", "pending", 200},
		} {
			base := prefix
			if step.method != "GET" {
				base = host
			}
			got := probe(step.method, base+"/orders/"+step.id, "", "", step.code)
			if !strings.Contains(got, step.status) {
				t.Fatal(step, got)
			}
		}
		if got := probe("GET", "/sandboxes/github/user", "", "", 200); !strings.Contains(got, "octocat") {
			t.Fatal(got)
		}
	})
}

func workspaceTestCall(t *testing.T, router *mux.Router) mappingCall {
	return func(method, path, token, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s: %d want %d, %s", method, path, rec.Code, want, rec.Body.String())
		}
		return rec.Body.String()
	}
}
