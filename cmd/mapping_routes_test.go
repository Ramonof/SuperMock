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

func checkMappingUpdate(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	id := uuid.NewString()
	input := `{"id":"` + id + `","name":"original","metadata":{"test":"edit"},"request":{"method":"GET","urlPath":"/before"},"response":{"body":"original"}}`
	call("POST", base, owner, input, 201)
	call("POST", base, owner, `{"name":"taken","metadata":{"test":"edit"},"request":{"method":"GET","urlPath":"/taken"},"response":{"body":"taken"}}`, 201)
	path := base + "/" + id
	var original testMapping
	if err := json.Unmarshal([]byte(call("GET", local+"/"+id, reader, "", 200)), &original); err != nil || original.ID == "" {
		t.Fatal(original, err)
	}
	next := `{"name":"revised","metadata":{"test":"edit","updated":true},"request":{"method":"GET","urlPath":"/after"},"response":{"body":"updated","status":203}}`
	call("PUT", path, reader, next, 403)
	call("PUT", base+"/"+uuid.NewString(), owner, next, 404)
	call("PUT", path, owner, `{"id":"`+uuid.NewString()+`",`+next[1:], 400)
	call("PUT", path, owner, `{"id":"`+id+`","uuid":"`+uuid.NewString()+`",`+next[1:], 400)
	call("PUT", path, owner, strings.Replace(next, "/after", "/taken", 1), 409)
	call("PUT", path, owner, next+"{}", 400)
	if old := call("GET", "/projects/"+project+"/before", "", "", 200); old != "original" {
		t.Fatal(old)
	}
	written := call("PUT", path, owner, next, 200)
	var got testMapping
	if err := json.Unmarshal([]byte(written), &got); err != nil || got.ID != id || got.UUID != id || got.Name != "revised" || !strings.Contains(string(got.Metadata), "updated") {
		t.Fatal(written, err)
	}
	if body := call("GET", "/projects/"+project+"/after", "", "", 203); body != "updated" {
		t.Fatal(body)
	}
	call("GET", "/projects/"+project+"/before", "", "", 404)
	call("PUT", local+"/"+original.ID, owner, written, 200)
	if now := call("GET", path, reader, "", 200); now != written {
		t.Fatal(written, now)
	}
	call("POST", base+"/remove-by-metadata", owner, `{"matchesJsonPath":{"expression":"$.test","equalTo":"edit"}}`, 200)
}

func checkMappingDelete(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	cloud := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	for _, base := range []string{cloud, local} {
		var mapping testMapping
		created := call("POST", base, owner, `{"request":{"urlPath":"/delete-me"},"response":{"body":"ok"}}`, 201)
		if err := json.Unmarshal([]byte(created), &mapping); err != nil || mapping.ID == "" {
			t.Fatal(created, err)
		}
		path := base + "/" + mapping.ID
		call("DELETE", path, "", "", 401)
		call("DELETE", path, reader, "", 403)
		call("DELETE", path+"?other=1", owner, "", 400)
		call("DELETE", path, owner, "{}", 400)
		call("DELETE", "/api/v1/mock-apis/2147483647/mappings/"+mapping.ID, owner, "", 404)
		call("GET", path, reader, "", 200)
		call("DELETE", path, owner, "", 200)
		call("GET", path, reader, "", 404)
		call("DELETE", path, owner, "", 404)
	}
}

func checkMappingRemoval(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString()}
	for _, id := range ids {
		call("POST", base, owner, `{"id":"`+id+`","request":{"urlPath":"/`+id+`"},"response":{"body":"ok"}}`, 201)
	}
	var row testMapping
	if err := json.Unmarshal([]byte(call("GET", local+"/"+ids[1], reader, "", 200)), &row); err != nil {
		t.Fatal(err)
	}
	batch := func(a, b string) string { return `{"mappings":[{"id":"` + a + `"},{"id":"` + b + `"}]}` }
	valid := batch(ids[0], row.ID)
	for _, bad := range []string{`{}`, `{"mappings":[]}`, `{"mappings":[{}]}`, valid + "{}", batch(ids[0], ids[0]), batch(ids[0], "x"), `{"mappings":[{"id":"1","id":"2"}]}`, `{"mappings":[{"id":"1","filter":"x"}]}`} {
		call("POST", base+"/remove", owner, bad, 400)
	}
	call("POST", base+"/remove", reader, valid, 403)
	call("POST", base+"/remove?limit=1", owner, valid, 400)
	call("POST", base+"/remove", owner, batch(ids[0], uuid.NewString()), 404)
	call("POST", local+"/remove", owner, batch(ids[1], row.ID), 404)
	for _, id := range ids {
		call("GET", base+"/"+id, reader, "", 200)
	}
	call("POST", base+"/remove", owner, valid, 200)
	for _, id := range ids[:2] {
		call("GET", base+"/"+id, reader, "", 404)
	}
	call("GET", base+"/"+ids[2], reader, "", 200)
	call("POST", local+"/remove", owner, `{"mappings":[{"id":"`+ids[2]+`"}]}`, 200)
}

func checkMappingClear(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	for _, path := range []string{"/alpha", "/beta"} {
		call("POST", base, owner, `{"request":{"urlPath":"`+path+`"},"response":{"body":"ok"}}`, 201)
	}
	call("DELETE", base, "", "", 401)
	call("DELETE", base, reader, "", 403)
	call("DELETE", base+"?limit=1", owner, "", 400)
	call("DELETE", local, owner, `{"mappings":[]}`, 400)
	call("DELETE", "/api/v1/projects/2147483647/mappings", owner, "", 404)
	if before := call("GET", local, reader, "", 200); !strings.Contains(before, `"total":2`) {
		t.Fatal(before)
	}
	call("DELETE", base, owner, "", 200)
	if after := call("GET", base, reader, "", 200); !strings.Contains(after, `"total":0`) {
		t.Fatal(after)
	}
	call("DELETE", local, owner, "", 200)
}
