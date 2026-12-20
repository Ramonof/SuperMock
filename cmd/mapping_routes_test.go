package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

type mappingCall = func(string, string, string, string, int) string

type testMapping struct {
	ID       string
	UUID     string
	Name     string
	Metadata json.RawMessage
	Response struct {
		Body   string
		Status int
	}
}

func checkMappingRead(t *testing.T, call mappingCall, owner, reader, id string) {
	t.Helper()
	local := "/api/v1/projects/" + id
	cloud := "/api/v1/mock-apis/" + id + "/mappings"
	native := local + "/mappings"
	call("GET", cloud, "", "", 401)
	page := func(path string, total, count int) []testMapping {
		t.Helper()
		raw := call("GET", path, reader, "", 200)
		var p struct {
			Meta     struct{ Total int }
			Mappings []testMapping
		}
		if err := json.Unmarshal([]byte(raw), &p); err != nil || p.Mappings == nil || len(p.Mappings) != count || p.Meta.Total != total {
			t.Fatal(path, raw, err)
		}
		return p.Mappings
	}
	page(cloud, 0, 0)
	call("POST", local+"/wiremock", owner, `{"mappings":[{"name":"first","request":{"urlPath":"/one"},"response":{"body":"hello"},"metadata":{"group":"page"}},{"name":"second","request":{"urlPath":"/two"},"response":{"status":201},"metadata":{"group":"page"}}]}`, 200)
	first := page(cloud+"?limit=1", 2, 1)[0]
	second := page(cloud+"?offset=1&limit=2", 2, 1)[0]
	if uuid.Validate(first.ID) != nil || first.UUID != first.ID || first.Name != "first" || first.Response.Body != "hello" || second.ID == first.ID || second.Response.Status != 201 {
		t.Fatal(first, second)
	}
	page(cloud+"?offset=999", 2, 0)
	page(cloud+"?limit=0", 2, 0)
	for _, q := range []string{"limit=-2", "limit=10&limit=2", "offset=abc", "offset=2147483648", "skip=1", "limit="} {
		call("GET", cloud+"?"+q, reader, "", 400)
	}
	legacy := page(native, 2, 2)[0]
	for _, key := range []string{first.ID, legacy.ID, strings.ToUpper(first.ID)} {
		body := call("GET", cloud+"/"+key, reader, "", 200)
		var got testMapping
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.ID != first.ID || got.Name != "first" || got.Response.Body != "hello" || !strings.Contains(string(got.Metadata), "page") {
			t.Fatal(body, err)
		}
	}
	call("GET", cloud+"/"+uuid.NewString(), reader, "", 404)
	call("GET", cloud+"/bad-id", reader, "", 400)
	call("GET", cloud+"/0", reader, "", 400)
	call("GET", cloud+"/"+first.ID+"?offset=1", reader, "", 400)
	match := `{"matchesJsonPath":{"expression":"$.group","equalTo":"page"}}`
	if found := call("POST", cloud+"/find-by-metadata", reader, match, 200); !strings.Contains(found, first.ID) || !strings.Contains(found, second.ID) {
		t.Fatal(found)
	}
	call("POST", native+"/remove-by-metadata", owner, match, 200)
	call("GET", cloud+"/"+first.ID, reader, "", 404)
	page(native, 0, 0)
}

func checkMappingCreate(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	id := uuid.NewString()
	raw := `{"name":"created","metadata":{"test":"create"},"request":{"urlPath":"/created","method":"GET"},"response":{"body":"from mapping","status":202}}`
	withID := `{"uuid":"` + id + `","persistent":true,` + raw[1:]
	call("POST", base, reader, raw, 403)
	call("POST", base+"?limit=1", owner, raw, 400)
	for _, bad := range []string{
		raw + raw, `{"mappings":[` + raw + `]}`, `{"id":"1",` + raw[1:],
		`{"id":"` + uuid.NewString() + `",` + withID[1:],
		`{"persistent":false,` + raw[1:], `{"unknown":1,` + raw[1:],
		strings.Replace(raw, `"status":202`, `"status":202,"status":200`, 1),
		`{"request":{"urlPath":"/out"},"response":{"proxyBaseUrl":"https://example.invalid"}}`,
	} {
		call("POST", base, owner, bad, 400)
	}
	call("POST", "/api/v1/mock-apis/2147483647/mappings", owner, raw, 404)
	created := call("POST", base, owner, withID, 201)
	var got testMapping
	if err := json.Unmarshal([]byte(created), &got); err != nil || got.ID != id || got.UUID != id || got.Response.Status != 202 || !strings.Contains(created, `"persistent":true`) {
		t.Fatal(created, err)
	}
	if body := call("GET", "/projects/"+project+"/created", "", "", 202); body != "from mapping" {
		t.Fatal(body)
	}
	call("POST", base, owner, raw, 409)
	second := strings.ReplaceAll(withID, "created", "other")
	call("POST", base, owner, second, 409)
	created = call("POST", base, owner, strings.ReplaceAll(raw, "created", "other"), 201)
	if err := json.Unmarshal([]byte(created), &got); err != nil || got.ID == id || uuid.Validate(got.ID) != nil {
		t.Fatal(created, err)
	}
	if cleanup := call("POST", base+"/remove-by-metadata", owner, `{"equalToJson":{"test":"create"}}`, 200); !strings.Contains(cleanup, `"deleted":2`) {
		t.Fatal(cleanup)
	}
}
