package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"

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
	t.Setenv("SUPERMOCK_TOKEN", login(username, pwd))
	member := openMCPSession(t, api)
	if got := member.call("who_am_i", map[string]any{}, false); !strings.Contains(got, username) {
		t.Fatal(got)
	}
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
	for tool, args := range map[string]map[string]any{"update_stub_mapping": update, "delete_stub_mapping": remove, "clear_mock_api": search} {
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
	admin.call("delete_stub_mapping", remove, false)
	admin.call("import_stubs_to_mock_api", input, false)
	if got := admin.call("clear_mock_api", search, false); got != `{"deleted":1}` {
		t.Fatal(got)
	}
	if got := member.call("search_stub_mappings", search, false); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
}
