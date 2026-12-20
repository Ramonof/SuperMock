package rest

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuiltinOkta(t *testing.T) {
	c := newBuiltinClient(t, "okta")
	const users = "/api/v1/users"
	const input = `{"profile":{"firstName":"Jane","lastName":"Lee","email":"jane@example.org","login":"jane@example.org"},"credentials":{"password":{"value":"not-for-storage"}}}`
	c.object("POST", users, "{}", 400)
	active := c.object("POST", users, input, 200)
	id := active["id"].(string)
	path := users + "/" + id
	if !strings.HasPrefix(id, "00u") || active["status"] != "ACTIVE" || active["credentials"] != nil {
		t.Fatal(active)
	}
	staged := c.object("POST", users+"?activate=false", strings.ReplaceAll(input, "jane@", "bob@"), 200)
	if staged["status"] != "STAGED" || staged["id"] == id {
		t.Fatal(staged)
	}
	c.object("POST", users+"/"+staged["id"].(string)+"/lifecycle/suspend", "", 400)
	list := func(url string) []map[string]any {
		t.Helper()
		w := c.send("GET", url, "", nil, 200)
		var values []map[string]any
		if strings.Contains(w.Body.String(), "not-for-storage") || json.Unmarshal(w.Body.Bytes(), &values) != nil {
			t.Fatal("invalid or sensitive directory response")
		}
		return values
	}
	if len(list(users)) != 2 || list("/api/v1/groups")[0]["id"] != list(path + "/groups")[0]["id"] {
		t.Fatal("users or memberships")
	}
	changed := c.object("POST", path, `{"profile":{"firstName":"A \"quote\"","password":"not-for-storage"},"status":"DEPROVISIONED"}`, 200)
	fields := changed["profile"].(map[string]any)
	if fields["firstName"] != `A "quote"` || fields["lastName"] != "Lee" || fields["password"] != nil || changed["status"] != "ACTIVE" {
		t.Fatal(changed)
	}
	c.object("POST", path, "{}", 400)
	c.send("POST", path+"/lifecycle/suspend", "", nil, 200)
	if c.object("GET", path, "", 200)["status"] != "SUSPENDED" {
		t.Fatal("not suspended")
	}
	c.object("POST", path+"/lifecycle/suspend", "", 400)
	c.send("POST", path+"/lifecycle/unsuspend", "", nil, 200)
	if c.object("GET", path, "", 200)["status"] != "ACTIVE" {
		t.Fatal("not active")
	}
	newBuiltinClient(t, "okta").object("GET", path, "", 404)
	c.send("DELETE", path, "", nil, 204)
	if c.object("GET", path, "", 200)["status"] != "DEPROVISIONED" {
		t.Fatal("not deactivated")
	}
	c.send("DELETE", path, "", nil, 204)
	c.object("GET", path, "", 404)
	c.object("GET", path+"/groups", "", 404)
	c.object("DELETE", path, "", 404)
	if len(list(users)) != 1 {
		t.Fatal("wrong user deleted")
	}
}
