package rest

import (
	"encoding/json"
	"testing"
)

func TestBuiltinGitHub(t *testing.T) {
	c := newBuiltinClient(t, "github")
	const repo = "/repos/demo/client"
	const issues = repo + "/issues"
	if c.object("GET", "/user", "", 200)["login"] != "octocat" || c.object("GET", repo, "", 200)["full_name"] != "demo/client" {
		t.Fatal("repository")
	}
	c.object("POST", issues, "{}", 422)
	c.object("PATCH", issues+"/1", `{"title":"ghost"}`, 404)
	const title = "Кавычки \" & <test> {{now}}"
	data, _ := json.Marshal(map[string]string{"title": title, "body": "test"})
	for i, path := range []string{issues, issues, "/repos/demo/server/issues", "/repos/other/client/issues"} {
		got := c.object("POST", path, string(data), 201)
		want := 1
		if i == 1 {
			want = 2
		}
		if got["number"] != float64(want) || got["title"] != title || got["state"] != "open" {
			t.Fatal(path, got)
		}
	}
	updated := c.object("PATCH", issues+"/1", `{"state":"closed","body":"edited \"note\"","number":17}`, 200)
	if updated["title"] != title || updated["state"] != "closed" || updated["number"] != float64(1) || updated["body"] != `edited "note"` {
		t.Fatal(updated)
	}
	if c.object("GET", issues+"/1", "", 200)["state"] != "closed" || c.object("GET", "/repos/demo/server/issues/1", "", 200)["state"] != "open" {
		t.Fatal("state leaked")
	}
	if c.object("PATCH", issues+"/1", `{"state":"open","title":"Renamed"}`, 200)["title"] != "Renamed" {
		t.Fatal("update")
	}
	var list []map[string]any
	w := c.send("GET", issues+"?state=all", "", nil, 200)
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list) != 2 {
		t.Fatal(w.Body.String())
	}
	c.object("GET", issues+"/3", "", 404)
	newBuiltinClient(t, "github").object("GET", issues+"/1", "", 404)
}
