package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func checkMetadataRead(t *testing.T, call func(string, string, string, string, int) string, admin, member, id string) {
	t.Helper()
	root := "/api/v1/projects/" + id
	raw := `{"name":"stock","metadata":{"outer":{"inner":42},"team":"warehouse"},"request":{"method":"GET","urlPath":"/stock"},"response":{"body":"stock"}}`
	call("POST", root+"/wiremock", admin, raw, 200)
	pattern := `{"matchesJsonPath":{"expression":"$.outer","equalToJson":"{ \"inner\": 42 }"}}`
	for _, url := range []string{root, "/api/v1/mock-apis/" + id} {
		path := url + "/mappings/find-by-metadata"
		call("POST", path, "", pattern, 401)
		call("POST", url+"/mappings/remove-by-metadata", member, pattern, 403)
		call("POST", url+"/requests/remove-by-metadata", member, pattern, 403)
		var result struct {
			Meta     struct{ Total int }
			Mappings []struct {
				ID       string
				Metadata json.RawMessage
			}
		}
		body := call("POST", path, member, pattern, 200)
		if err := json.Unmarshal([]byte(body), &result); err != nil || result.Meta.Total != 1 || len(result.Mappings) != 1 || result.Mappings[0].ID == "" || !strings.Contains(string(result.Mappings[0].Metadata), "warehouse") {
			t.Fatal(body, err)
		}
	}
	call("GET", "/projects/"+id+"/stock?hidden=1", "", "", 200)
	remove := root + "/mappings/remove-by-metadata"
	call("POST", remove, admin, `{"contains":"x","contains":"warehouse"}`, 400)
	call("POST", remove, admin, `{}`, 400)
	if body := call("POST", remove, admin, pattern, 200); !strings.Contains(body, `"deleted":1`) {
		t.Fatal(body)
	}
	if body := call("POST", remove, admin, pattern, 200); !strings.Contains(body, `"deleted":0`) {
		t.Fatal(body)
	}
	if body := call("POST", root+"/mappings/find-by-metadata", member, pattern, 200); !strings.Contains(body, `"total":0`) {
		t.Fatal(body)
	}
	logPath := "/api/v1/mock-apis/" + id + "/requests/remove-by-metadata"
	call("POST", logPath, admin, `{}`, 400)
	var response struct {
		Requests []struct {
			URL        string
			Method     string
			LoggedDate int64
		}
	}
	raw = call("POST", logPath, admin, pattern, 200)
	if err := json.Unmarshal([]byte(raw), &response); err != nil || len(response.Requests) != 1 || response.Requests[0].URL != "/stock" || response.Requests[0].Method != "GET" || response.Requests[0].LoggedDate <= 0 || strings.Contains(raw, "hidden") {
		t.Fatal(raw, err)
	}
	if again := call("POST", root+"/requests/remove-by-metadata", admin, pattern, 200); !strings.Contains(again, `"requests":[]`) {
		t.Fatal(again)
	}
}
