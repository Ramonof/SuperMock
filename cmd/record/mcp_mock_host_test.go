package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
	"github.com/google/uuid"
)

func TestMCPCreateWithHostname(t *testing.T) {
	s := connectMCP(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/mock-apis" {
			t.Error(r.Method, r.URL.Path)
			w.WriteHeader(404)
			return
		}
		var data struct {
			API struct{ Name, Hostname string } `json:"mockApi"`
		}
		if json.NewDecoder(r.Body).Decode(&data) != nil || data.API.Name != "Orders" {
			t.Error("bad mock API payload")
		}
		switch data.API.Hostname {
		case "shop":
			fmt.Fprint(w, `{"mockApi":{"id":"17","name":"Orders","hostname":"shop","host":"shop.mocks.test"}}`)
		case "taken":
			http.Error(w, "secret detail", 409)
		case "other":
			fmt.Fprint(w, `{"mockApi":{"id":"18","name":"Orders","hostname":"unexpected","host":"unexpected.mocks.test"}}`)
		default:
			t.Error(data)
		}
	})
	for _, invalid := range []string{"a.b", "bad:8080", "../route", " ", strings.Repeat("x", 64)} {
		s.call("create_mock_api", map[string]any{"name": "Orders", "hostname": invalid}, true)
	}
	got := s.call("create_mock_api", map[string]any{"name": " Orders ", "hostname": "Shop", "type": "graphql"}, false)
	if got != `{"id":"17","name":"Orders","hostname":"shop","host":"shop.mocks.test"}` {
		t.Fatal(got)
	}
	if got := s.call("create_mock_api", map[string]any{"name": "Orders", "hostname": "taken"}, true); !strings.Contains(got, "409") || strings.Contains(got, "secret detail") {
		t.Fatal(got)
	}
	s.call("create_mock_api", map[string]any{"name": "Orders", "hostname": "other"}, true)
}

// Connect to the disposable server directly, with the returned authority in
// Host. No external DNS, proxy, or network route to a public address is needed.
func checkMCPMockHost(t *testing.T, api string, member *mcpTestSession, client *adminClient) {
	t.Helper()
	label := "shop-" + uuid.NewString()
	created := member.call("create_mock_api", map[string]any{"name": label, "hostname": label}, false)
	var entry models.MockAPI
	if json.Unmarshal([]byte(created), &entry) != nil || entry.ID < 1 || entry.Hostname != label || !strings.HasPrefix(entry.Host, label+".") {
		t.Fatal(created)
	}
	ctx := context.Background()
	var result struct {
		API models.MockAPI `json:"mockApi"`
	}
	if err := client.requestWithType(ctx, "GET", fmt.Sprintf("/mock-apis/%d", entry.ID), nil, "application/json", &result); err != nil || result.API != entry {
		t.Fatal(result, err)
	}
	if got := member.call("create_mock_api", map[string]any{"name": label + "-2", "hostname": label}, true); !strings.Contains(got, "409") {
		t.Fatal(got)
	}
	id := fmt.Sprint(entry.ID)
	member.call("import_stubs_to_mock_api", map[string]any{
		"mockApiId": id, "stubsJson": `{"name":"shop","request":{"method":"GET","urlPath":"/orders"},"response":{"status":200,"body":"{{request.host}}|{{request.url}}","transformers":["response-template"]}}`,
	}, false)
	check := func(host, path string, auth bool, status int, want string) {
		t.Helper()
		req, err := http.NewRequest("GET", api+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if host != "" {
			req.Host = host
		}
		if auth {
			req.SetBasicAuth("client", "mock-password")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != status || want != "" && string(data) != want {
			t.Fatal(host, path, res.StatusCode, string(data), err)
		}
	}
	check(entry.Host, "/orders?item=7", false, 200, entry.Host+"|/orders?item=7")
	check(entry.Host, "/api/v1/mock-apis/"+id, false, 404, "")
	check(entry.Host, "/projects/"+id+"/orders", false, 404, "")
	auth := []byte(`{"type":"basic","username":"client","password":"mock-password"}`)
	if err := client.requestWithType(ctx, "PUT", "/projects/"+id+"/settings/mock-auth", auth, "application/json", nil); err != nil {
		t.Fatal(err)
	}
	check(entry.Host, "/orders", false, 401, "")
	check("", "/projects/"+id+"/orders", false, 401, "")
	check(entry.Host, "/orders", true, 200, entry.Host+"|/orders")
	member.call("delete_mock_api", map[string]any{"mockApiId": id}, false)
	check(entry.Host, "/orders", true, 404, "")
}
