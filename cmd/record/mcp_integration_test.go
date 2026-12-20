package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
)

// Run only against a disposable instance. The test creates accounts and projects.
func TestMCPProjectPermissions(t *testing.T) {
	api, password := os.Getenv("SUPERMOCK_MCP_TEST_API"), os.Getenv("SUPERMOCK_MCP_TEST_PASSWORD")
	if api == "" || password == "" {
		t.Skip("requires a disposable SuperMock API")
	}
	ctx := context.Background()
	login := func(user, pass string) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"user": user, "pwd": pass})
		res, err := http.Post(api+"/api/v1/login", "application/json", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var data struct {
			Token string `json:"accessToken"`
		}
		if res.StatusCode != 200 || json.NewDecoder(res.Body).Decode(&data) != nil || data.Token == "" {
			t.Fatal("login failed", res.StatusCode)
		}
		return data.Token
	}
	t.Setenv("SUPERMOCK_TOKEN", login("browser", password))
	admin := openMCPSession(t, api)
	client, err := newAdminClient(api)
	if err != nil {
		t.Fatal(err)
	}
	management := mcpTools{admin: client}
	name := "mcp-" + uuid.NewString()
	checkTemplatesSync(t, api, name, client)
	created := admin.call("create_mock_api", map[string]any{"name": name}, false)
	var p mockAPI
	if json.Unmarshal([]byte(created), &p) != nil || p.ID == "" {
		t.Fatal(created)
	}
	username, pwd := "reader-"+uuid.NewString(), uuid.NewString()
	body, _ := json.Marshal(map[string]string{"username": username, "password": pwd})
	var reader struct {
		ID int `json:"id"`
	}
	if err := management.request(ctx, "POST", "/users", body, &reader); err != nil {
		t.Fatal(err)
	}
	memberSession := login(username, pwd)
	t.Setenv("SUPERMOCK_TOKEN", memberSession)
	member := openMCPSession(t, api)
	if got := member.call("who_am_i", map[string]any{}, false); !strings.Contains(got, username) {
		t.Fatal(got)
	}
	var personal struct {
		ID    string `json:"id"`
		Token string `json:"apiToken"`
	}
	memberClient, err := newAdminClient(api)
	if err != nil {
		t.Fatal(err)
	}
	if err := memberClient.requestWithType(ctx, "GET", "/mock-apis/"+p.ID, nil, "application/json", nil); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal("unshared project metadata should be inaccessible", err)
	}
	checkMCPTemplateCreation(t, name, member)
	checkBuiltinTemplateCLI(t, api, name, member)
	checkMCPMockHost(t, api, member, memberClient)
	checkMockAPICommands(t, api, p.ID)
	if err := memberClient.requestWithType(ctx, "POST", "/users/self/regenerate-api-token", []byte("{}"), "application/json", &personal); err != nil || personal.Token == "" {
		t.Fatal("could not create test token", err)
	}
	t.Setenv("SUPERMOCK_TOKEN", personal.Token)
	pat := openMCPSession(t, api, "--read-only")
	if result := pat.call("who_am_i", map[string]any{}, false); !strings.Contains(result, username) || strings.Contains(result, personal.Token) {
		t.Fatal("personal identity mismatch")
	}
	revoke, err := newAdminClient(api)
	if err != nil {
		t.Fatal(err)
	}
	if err := revoke.requestWithType(ctx, "DELETE", "/users/self/api-token?id="+personal.ID, nil, "application/json", nil); err != nil {
		t.Fatal(err)
	}
	if got := pat.call("who_am_i", map[string]any{}, true); !strings.Contains(got, "401") || strings.Contains(got, personal.Token) {
		t.Fatal("revoked identity accepted")
	}
	t.Setenv("SUPERMOCK_TOKEN", memberSession)
	search := map[string]any{"mockApiId": p.ID}
	if got := member.call("search_stub_mappings", search, true); !strings.Contains(got, "403") {
		t.Fatal(got)
	}
	if err := management.request(ctx, "PUT", "/projects/"+p.ID+"/roles/user/"+strconv.Itoa(reader.ID), []byte(`{"role":"read"}`), nil); err != nil {
		t.Fatal(err)
	}
	if got := member.call("search_my_mock_apis", map[string]any{"query": name}, false); !strings.Contains(got, p.ID) {
		t.Fatal(got)
	}
	mapping := func(text string) string {
		return fmt.Sprintf(`{"name":"orders","request":{"method":"GET","urlPath":"/orders"},"response":{"status":200,"body":"%s"}}`, text)
	}
	input := map[string]any{"mockApiId": p.ID, "stubsJson": mapping("one")}
	if got := member.call("import_stubs_to_mock_api", input, true); !strings.Contains(got, "403") {
		t.Fatal(got)
	}
	admin.call("import_stubs_to_mock_api", input, false)
	var result struct {
		Mappings []struct {
			ID string `json:"id"`
		} `json:"mappings"`
	}
	got := member.call("search_stub_mappings", search, false)
	if json.Unmarshal([]byte(got), &result) != nil || len(result.Mappings) != 1 || result.Mappings[0].ID == "" {
		t.Fatal(got)
	}
	id := result.Mappings[0].ID
	update := map[string]any{"mockApiId": p.ID, "stubId": id, "stubJson": mapping("two")}
	remove := map[string]any{"mockApiId": p.ID, "stubId": id}
	for tool, args := range map[string]map[string]any{"update_stub_mapping": update, "delete_stub_mapping": remove, "clear_mock_api": search, "delete_mock_api": search} {
		if got := member.call(tool, args, true); !strings.Contains(got, "403") {
			t.Fatal(tool, got)
		}
	}
	admin.call("update_stub_mapping", update, false)
	resp, err := http.Get(api + "/projects/" + p.ID + "/orders")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || string(data) != "two" {
		t.Fatal(resp.StatusCode, string(data), err)
	}
	checkMCPJournal(t, api, p.ID, admin, member, &management)
	checkMCPSourceAccess(t, p.ID, reader.ID, admin, member, &management)
	checkMCPLocalizedDateColumn(t, p.ID, admin)
	admin.call("delete_stub_mapping", remove, false)
	admin.call("import_stubs_to_mock_api", input, false)
	if got := admin.call("clear_mock_api", search, false); got != `{"deleted":1}` {
		t.Fatal(got)
	}
	if got := member.call("search_stub_mappings", search, false); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
	checkMCPSettings(t, p.ID, admin, member, &management)
	checkMCPExamples(t, api, admin)
	t.Setenv("SUPERMOCK_TOKEN", management.admin.token)
	checkMCPRecording(t, api)
	checkMCPFiles(t, api)
	if err := management.request(ctx, "PUT", "/projects/"+p.ID+"/roles/user/"+strconv.Itoa(reader.ID), []byte(`{"role":"admin"}`), nil); err != nil {
		t.Fatal(err)
	}
	if got := member.call("delete_mock_api", search, false); got != `{"deleted":"`+p.ID+`"}` {
		t.Fatal(got)
	}
	if got := admin.call("delete_mock_api", search, true); !strings.Contains(got, "404") {
		t.Fatal(got)
	}
	if got := admin.call("search_my_mock_apis", map[string]any{"query": name}, false); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
}

func checkMCPJournal(t *testing.T, api, id string, admin, member *mcpTestSession, management *mcpTools) {
	t.Helper()
	input := map[string]any{"mockApiId": id}
	for _, name := range []string{"reset_state", "reset_request_journal"} {
		if got := member.call(name, input, true); !strings.Contains(got, "403") {
			t.Fatal(name, got)
		}
	}
	if err := management.request(context.Background(), "PUT", "/projects/"+id+"/journal-settings", []byte(`{"recordBodies":true,"headerNames":["X-Region"]}`), nil); err != nil {
		t.Fatal(err)
	}
	send := func(path string) {
		req, err := http.NewRequest("POST", api+"/projects/"+id+path, strings.NewReader(`{"sku":"blue"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Region", "east")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	send("/check/12")
	send("/other")
	query := map[string]any{"mockApiId": id, "method": "POST|PUT", "url": "^/check/[0-9]+$", "headerName": "x-region", "headerValuePattern": "ea.*", "bodyPattern": ".*blue.*", "bodyJsonPath": "$.sku", "bodyJsonPathValuePattern": "blu.*", "limit": 1}
	find := func() string { return member.call("search_request_journal", query, false) }
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(find(), "/check/12") {
		if time.Now().After(deadline) {
			t.Fatal("missing filtered request", find(), member.call("search_request_journal", input, false))
		}
		time.Sleep(40 * time.Millisecond)
	}
	admin.call("reset_state", input, false)
	if !strings.Contains(find(), "/check/12") {
		t.Fatal("state reset cleared the journal")
	}
	admin.call("reset_request_journal", input, false)
	if got := find(); got != `{"requests":[]}` {
		t.Fatal(got)
	}
}

func checkMCPSourceAccess(t *testing.T, project string, user int, admin, member *mcpTestSession, management *mcpTools) {
	t.Helper()
	ctx := context.Background()
	name := "stock-" + uuid.NewString()
	cols := []map[string]any{
		{"name": "sku", "type": map[string]string{"name": "STRING"}},
		{"name": "qty", "type": map[string]string{"name": "INTEGER"}},
	}
	definition := map[string]any{"name": name, "type": "CSV", "columnsMetadata": cols, "rows": [][]string{{"box", "4"}}}
	create := map[string]any{"mockApiId": project, "dataSource": definition}
	member.call("create_data_source", create, true)
	admin.call("create_data_source", create, false)
	if got := admin.call("create_data_source", create, true); !strings.Contains(got, "409") {
		t.Fatal(got)
	}
	query := map[string]any{"q": strings.ToUpper(name)}
	got := admin.call("list_data_sources", query, false)
	var result struct{ DataSources []struct{ ID string } }
	if json.Unmarshal([]byte(got), &result) != nil || len(result.DataSources) != 1 || result.DataSources[0].ID == "" {
		t.Fatal(got)
	}
	id := result.DataSources[0].ID
	input := map[string]any{"dataSourceId": id}
	if got := member.call("list_data_sources", query, false); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
	for _, tool := range []string{"get_data_source", "get_data_source_data"} {
		if got := member.call(tool, input, true); !strings.Contains(got, "404") {
			t.Fatal(got)
		}
	}
	api := os.Getenv("SUPERMOCK_MCP_TEST_API")
	checkList := func(total int) {
		t.Helper()
		var out strings.Builder
		if err := runCommand([]string{"data-sources", "list", "--api", api, "-o", "json", "--query", strings.ToUpper(name)}, &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		var page sourcePage
		if json.Unmarshal([]byte(out.String()), &page) != nil || page.Meta["total"] != total || len(page.Sources) != total || total == 1 && page.Sources[0]["id"] != id {
			t.Fatal(out.String())
		}
	}
	checkList(0)
	grant := "/data-sources/" + id + "/roles/user/" + strconv.Itoa(user)
	if err := management.request(ctx, "PUT", grant, []byte(`{"role":"viewer"}`), nil); err != nil {
		t.Fatal(err)
	}
	checkList(1)
	var download strings.Builder
	if err := runCommand([]string{"data-sources", "pull", id, "--api", api}, &download, io.Discard); err != nil || download.String() != "sku,qty\nbox,4\n" {
		t.Fatal(err, download.String())
	}
	if got := member.call("get_data_source", input, false); !strings.Contains(got, `"rowCount":1`) || strings.Contains(got, "box") {
		t.Fatal(got)
	}
	if got := member.call("get_data_source_data", input, false); got != `{"csvData":"sku,qty\nbox,4\n"}` {
		t.Fatal(got)
	}
	pushCSV := func(values string) error {
		return dataSourcesCommand(ctx, []string{"push", id, "--api", api}, strings.NewReader(values), io.Discard, io.Discard)
	}
	if err := pushCSV("sku,qty\nviewer,6\n"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal(err)
	}
	upload := map[string]any{"dataSourceId": id, "csvData": "sku,qty\nnew,5\n"}
	rename := map[string]any{"dataSourceId": id, "dataSource": map[string]any{"name": name + "-new", "type": "CSV"}}
	for tool, args := range map[string]map[string]any{"update_data_source": rename, "update_data_source_data": upload, "delete_data_source": input} {
		if got := member.call(tool, args, true); !strings.Contains(got, "403") {
			t.Fatal(tool, got)
		}
	}
	if err := management.request(ctx, "PUT", grant, []byte(`{"role":"editor"}`), nil); err != nil {
		t.Fatal(err)
	}
	if err := pushCSV("sku,qty\neditor,7\n"); err != nil {
		t.Fatal(err)
	}
	if err := pushCSV("sku,qty\nbad,not-an-integer\n"); err == nil {
		t.Fatal("lost integer column")
	}
	if got := member.call("get_data_source_data", input, false); got != `{"csvData":"sku,qty\neditor,7\n"}` {
		t.Fatal(got)
	}
	member.call("update_data_source", rename, false)
	member.call("update_data_source_data", upload, false)
	upload["csvData"] = "sku,qty\nbroken,not-an-integer\n"
	member.call("update_data_source_data", upload, true)
	if got := member.call("get_data_source_data", input, false); got != `{"csvData":"sku,qty\nnew,5\n"}` {
		t.Fatal(got)
	}
	if got := member.call("get_data_source", input, false); !strings.Contains(got, name+"-new") || !strings.Contains(got, "INTEGER") {
		t.Fatal(got)
	}
	member.call("delete_data_source", input, true)
	definition["rows"] = [][]string{{"part", "8"}}
	member.call("update_data_source", map[string]any{"dataSourceId": id, "dataSource": definition}, false)
	if got := member.call("get_data_source_data", input, false); got != `{"csvData":"sku,qty\npart,8\n"}` {
		t.Fatal(got)
	}
	if err := management.request(ctx, "DELETE", grant, nil, nil); err != nil {
		t.Fatal(err)
	}
	member.call("get_data_source_data", input, true)
	admin.call("delete_data_source", input, false)
	admin.call("get_data_source", input, true)
}

func checkMCPSettings(t *testing.T, id string, admin, member *mcpTestSession, management *mcpTools) {
	t.Helper()
	for kind, fields := range map[string]string{
		"chaos":             `{"enabled":false,"percentage":15,"delay_ms":250,"modes":["http_error"],"statuses":[503]}`,
		"delayDistribution": `{"delayDistribution":{"type":"fixed","milliseconds":9}}`,
		"state":             `{"state":{"defaultContextExpression":"visitor"}}`,
		"rateLimits":        `{"rateLimits":{"slow":{"rate":5,"unit":"minutes"}},"default":"slow"}`,
	} {
		var settings map[string]any
		if err := json.Unmarshal([]byte(fields), &settings); err != nil {
			t.Fatal(err)
		}
		settings["type"] = kind
		query := map[string]any{"mockApiId": id, "settingsType": kind}
		member.call("get_mock_api_settings", query, false)
		change := map[string]any{"mockApiId": id, "settings": settings}
		if got := member.call("update_mock_api_settings", change, true); !strings.Contains(got, "403") {
			t.Fatal(kind, got)
		}
		expected, _ := json.Marshal(settings)
		if got := admin.call("update_mock_api_settings", change, false); got != string(expected) {
			t.Fatal(kind, got, string(expected))
		}
		if got := member.call("get_mock_api_settings", query, false); got != string(expected) {
			t.Fatal(kind, got, string(expected))
		}
	}
	query := map[string]any{"mockApiId": id, "settingsType": "openapi"}
	if got := member.call("get_mock_api_settings", query, false); !strings.Contains(got, `"enabled":false`) {
		t.Fatal(got)
	}
	path := "/projects/" + id + "/openapi-contract"
	doc := []byte("openapi: 3.0.0\ninfo: {title: Weather, version: '1'}\npaths: {}\n# unchanged\n")
	if err := management.requestWithType(context.Background(), "PUT", path+"?revision=0", doc, "application/yaml", nil); err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	got := member.call("get_mock_api_settings", query, false)
	if json.Unmarshal([]byte(got), &settings) != nil || settings["revision"] == nil || settings["document"] != nil || settings["mode"] != "hard" {
		t.Fatal(got)
	}
	settings["mode"] = "soft"
	change := map[string]any{"mockApiId": id, "settings": settings}
	if got := member.call("update_mock_api_settings", change, true); !strings.Contains(got, "403") {
		t.Fatal(got)
	}
	if got := admin.call("update_mock_api_settings", change, false); !strings.Contains(got, `"mode":"soft"`) {
		t.Fatal(got)
	}
	admin.call("update_mock_api_settings", change, true)
	if err := json.Unmarshal([]byte(admin.call("get_mock_api_settings", query, false)), &settings); err != nil {
		t.Fatal(err)
	}
	settings["mode"] = "none"
	settings["portalSecurity"] = "OIDC"
	settings["publicDocumentation"] = true
	if got := admin.call("update_mock_api_settings", change, false); !strings.Contains(got, `"mode":"none"`) || !strings.Contains(got, `"portalSecurity":"OIDC"`) || !strings.Contains(got, `"publicDocumentation":true`) {
		t.Fatal(got)
	}
	raw, err := management.admin.download(context.Background(), path, 2<<20, false)
	if err != nil || string(raw) != string(doc) {
		t.Fatal(err, string(raw))
	}
}

func checkMCPExamples(t *testing.T, api string, admin *mcpTestSession) {
	t.Helper()
	var project mockAPI
	got := admin.call("create_mock_api", map[string]any{"name": "guides-" + uuid.NewString()}, false)
	if json.Unmarshal([]byte(got), &project) != nil || project.ID == "" {
		t.Fatal(got)
	}
	source := sourceDefinition{Type: "CSV", Name: "stock", Columns: []models.SourceColumn{
		{Name: "sku", Type: models.SourceColumnType{Name: "STRING"}},
		{Name: "qty", Type: models.SourceColumnType{Name: "INTEGER"}},
	}, Rows: [][]string{{"box", "4"}}}
	admin.call("create_data_source", map[string]any{"mockApiId": project.ID, "dataSource": source}, false)
	for _, name := range []string{"stub_creation", "stateful_stubbing", "data_driven_stubbing"} {
		article := mcpArticles[name]
		admin.call("import_stubs_to_mock_api", map[string]any{"mockApiId": project.ID, "stubsJson": "[" + strings.Join(article.Mappings, ",") + "]"}, false)
	}
	probe := admin.call("make_http_request", map[string]any{"method": "GET", "absoluteUrl": api + "/projects/" + project.ID + "/orders/42"}, false)
	if !strings.Contains(probe, `"status":200`) || !strings.Contains(probe, `"body":"ready"`) {
		t.Fatal(probe)
	}
	for _, example := range []struct {
		path   string
		status int
		body   string
	}{
		{"/orders/42", 200, "ready"}, {"/job", 202, "pending"}, {"/job", 200, "done"}, {"/stock", 200, `[{"qty":4,"sku":"box"}]`},
	} {
		res, err := http.Get(api + "/projects/" + project.ID + example.path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != example.status || string(data) != example.body {
			t.Fatal(example.path, err, res.StatusCode, string(data))
		}
	}
}

func checkMCPLocalizedDateColumn(t *testing.T, project string, admin *mcpTestSession) {
	t.Helper()
	name := "dates-" + uuid.NewString()
	source := sourceDefinition{Name: name, Type: "CSV", Columns: []models.SourceColumn{
		{Name: "due", Type: models.SourceColumnType{Name: "DATE", Format: "d MMMM yyyy", Locale: "ru-RU"}},
	}, Rows: [][]string{{"29 февраля 2024"}}}
	admin.call("create_data_source", map[string]any{"mockApiId": project, "dataSource": source}, false)
	list := admin.call("list_data_sources", map[string]any{"q": name}, false)
	var page sourcePage
	if json.Unmarshal([]byte(list), &page) != nil || len(page.Sources) != 1 {
		t.Fatal(list)
	}
	id := page.Sources[0]["id"]
	target := map[string]any{"dataSourceId": id}
	if got := admin.call("get_data_source", target, false); !strings.Contains(got, `"locale":"ru-RU"`) {
		t.Fatal(got)
	}
	change := map[string]any{"dataSourceId": id, "csvData": "due\n1 марта 2024\n"}
	admin.call("update_data_source_data", change, false)
	change["csvData"] = "due\n1 March 2024\n"
	admin.call("update_data_source_data", change, true)
	if got := admin.call("get_data_source_data", target, false); got != `{"csvData":"due\n1 марта 2024\n"}` {
		t.Fatal(got)
	}
	admin.call("delete_data_source", target, false)
}

// Exercise the same authenticated server with a regular user's CLI session.
func checkMockAPICommands(t *testing.T, api, unsharedID string) {
	t.Helper()
	run := func(args ...string) string {
		t.Helper()
		var out strings.Builder
		if err := runCommand(append(append([]string{"mock-apis"}, args...), "--api", api), &out, io.Discard); err != nil {
			t.Fatal(args, err)
		}
		return out.String()
	}
	name := "cli-" + uuid.NewString()
	if out := run("create", name, "--type=GraphQL", "--hostname", name); !strings.Contains(out, name+".") {
		t.Fatal(out)
	}
	var page struct {
		APIs []mockAPI `json:"mockApis"`
	}
	if err := json.Unmarshal([]byte(run("list", "--query", name, "-o", "json")), &page); err != nil || len(page.APIs) != 1 || page.APIs[0].Name != name {
		t.Fatal(page, err)
	}
	if err := runCommand([]string{"mock-apis", "delete", unsharedID, "--force", "--api", api}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal("unauthorized deletion", err)
	}
	dir := t.TempDir()
	projectID := page.APIs[0].ID
	src := t.TempDir()
	writePlayback(t, src, "mappings/example.json", singleImport)
	args := []string{"import", src, "--to", projectID, "--api", api}
	if err := runCommand(args, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	writePlayback(t, src, "mappings/example.json", strings.Replace(singleImport, "ok", "updated", 1))
	for _, step := range []struct{ policy, want string }{{"ignore", "ok"}, {"overwrite", "updated"}} {
		writePlayback(t, src, "policy.yaml", "import: {duplicatePolicy: "+step.policy+"}")
		if err := runCommand(append(args, "--import-config-file", filepath.Join(src, "policy.yaml")), io.Discard, io.Discard); err != nil {
			t.Fatal(step.policy, err)
		}
		if got := playbackRequest(t, "GET", api+"/projects/"+projectID+"/test", "", 202); got != step.want {
			t.Fatal(step.policy, got)
		}
	}
	if err := runCommand([]string{"import", src, "--to", unsharedID, "--api", api}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatal("unauthorized import", err)
	}
	run("pull", page.APIs[0].ID, "--wiremock-dir", dir)
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = preparePlayback(cfg, io.Discard); err != nil {
		t.Fatal(err)
	}
	cfgPath := writeManifest(t, "api: "+api+"\nservices: {first: {name: "+name+"-push, type: GraphQL}}")
	writePushService(t, cfgPath, "first")
	const contract = "openapi: 3.0.3\ninfo: {title: Test, version: '1'}\npaths:\n  /hello:\n    get:\n      responses:\n        '200': {description: OK}\n"
	const graph = "type Query { hello: String }"
	folder := filepath.Join(filepath.Dir(cfgPath), "first")
	writePlayback(t, folder, "openapi.yaml", contract)
	writePlayback(t, folder, "schema.graphql", graph)
	checkDocument := func(command, id, want string) {
		t.Helper()
		var out strings.Builder
		if err := runCommand([]string{command, "pull", id, "--api", api}, &out, io.Discard); err != nil || out.String() != want {
			t.Fatal(command, err, out.String())
		}
	}
	for i := 0; i < 2; i++ {
		if i == 1 {
			first, err := loadRecorderManifest(cfgPath, "")
			if err != nil {
				t.Fatal(err)
			}
			id := first.Services["first"].CloudID
			checkDocument("open-api", id, contract)
			checkDocument("graphql", id, graph)
			writePlayback(t, folder, "openapi.yaml", strings.Replace(contract, "Test", "Updated", 1))
			writePlayback(t, folder, "schema.graphql", strings.Replace(graph, "hello", "updated", 1))
		}
		if err = runCommand([]string{"mock-apis", "push", "first", "--config", cfgPath}, io.Discard, io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	linked, err := loadRecorderManifest(cfgPath, "")
	if err != nil {
		t.Fatal(err)
	}
	linkedID := linked.Services["first"].CloudID
	if linkedID == "" || playbackRequest(t, "GET", api+"/projects/"+linkedID+"/hello", "", 200) != "ok" {
		t.Fatal("new project unavailable")
	}
	checkDocument("open-api", linkedID, strings.Replace(contract, "Test", "Updated", 1))
	checkDocument("graphql", linkedID, strings.Replace(graph, "hello", "updated", 1))
	writePlayback(t, folder, "schema.graphql", "type Query {")
	writePlayback(t, folder, "stub-mappings.yaml", strings.Replace(firstPushBundle, "ok", "changed", 1))
	if err = runCommand([]string{"mock-apis", "push", "first", "--config", cfgPath}, io.Discard, io.Discard); err == nil {
		t.Fatal("accepted invalid schema")
	}
	if got := playbackRequest(t, "GET", api+"/projects/"+linkedID+"/hello", "", 200); got != "ok" {
		t.Fatal("partial project published", got)
	}
	checkPublishedGRPC(t, api, name+"-grpc", linkedID)
	run("delete", linkedID, "--force")
	run("delete", page.APIs[0].ID, "--force")
	if out := run("list", "--query", name, "-o", "json"); !strings.Contains(out, `"total":0`) {
		t.Fatal(out)
	}
}

func checkTemplatesSync(t *testing.T, api, slug string, client *adminClient) {
	t.Helper()
	dir := templateFixture(t, slug)
	run := func(want string, extra ...string) {
		t.Helper()
		var out strings.Builder
		args := []string{"templates", "sync", "--wiremock-dir", dir, "--api", api, "--no-prune"}
		if err := runCommand(append(args, extra...), &out, io.Discard); err != nil || !strings.Contains(out.String(), want) {
			t.Fatal(err, out.String())
		}
	}
	run("create ", "--dry-run")
	run("Synced 1")
	run("unchanged ")
	writePlayback(t, dir, "nested/example/stub-mappings.yaml", "mappings:\n  - "+strings.Replace(singleImport, "ok", "revised", 1)+"\n")
	run("update ")
	var saved models.APITemplate
	if err := client.requestWithType(context.Background(), "GET", "/api-templates/"+slug, nil, "", &saved); err != nil || len(saved.Mappings) != 1 || !strings.Contains(string(saved.Mappings[0]), "revised") || saved.Logo == nil || saved.OpenAPI != templateContract {
		t.Fatal(err, saved.Name)
	}
}
