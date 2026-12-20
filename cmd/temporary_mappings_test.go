package app

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func checkTemporaryMapping(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	id := uuid.NewString()
	endpoint := base + "/" + id
	raw := `{"id":"` + id + `","persistent":false,"metadata":{"suite":"temp"},"request":{"urlPath":"/temporary"},"response":{"body":"first"}}`
	created := call("POST", base, owner, raw, 201)
	if !strings.Contains(created, `"persistent":false`) {
		t.Fatal(created)
	}
	for _, url := range []string{base, endpoint, "/api/v1/projects/" + project + "/mappings/" + id} {
		if got := call("GET", url, reader, "", 200); !strings.Contains(got, `"persistent":false`) {
			t.Fatal(got)
		}
	}
	if got := call("POST", base+"/find-by-metadata", reader, `{"equalToJson":{"suite":"temp"}}`, 200); !strings.Contains(got, `"persistent":false`) {
		t.Fatal(got)
	}
	edit := strings.Replace(created, "first", "second", 1)
	call("PUT", endpoint, reader, edit, 403)
	call("PUT", endpoint, owner, edit, 200)
	if got := call("GET", "/projects/"+project+"/temporary", "", "", 200); got != "second" {
		t.Fatal(got)
	}
	saved := call("PUT", endpoint, owner, strings.Replace(edit, `"persistent":false`, `"persistent":true`, 1), 200)
	if !strings.Contains(saved, `"persistent":true`) {
		t.Fatal(saved)
	}
	call("PUT", endpoint, owner, raw, 200)
	call("DELETE", base, owner, "", 200)
}

func checkMappingReset(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	id := uuid.NewString()
	original := `{"id":"` + id + `","request":{"urlPath":"/default"},"response":{"body":"original"}}`
	call("POST", base, owner, original, 201)
	before := call("GET", local+"/"+id, reader, "", 200)
	active := `{"persistent":false,"request":{"urlPath":"/default"},"response":{"body":"override"}}`
	call("PUT", base+"/"+id, owner, active, 200)
	call("PUT", base+"/"+id, owner, strings.Replace(active, "override", "again", 1), 200)
	call("POST", base, owner, strings.Replace(active, "/default", "/standalone", 1), 201)
	call("POST", base+"/reset", reader, "", 403)
	call("POST", base+"/reset", owner, "{}", 400)
	call("POST", base+"/reset?limit=1", owner, "", 400)
	call("POST", "/api/v1/mock-apis/2147483647/mappings/reset", owner, "", 404)
	if got := call("GET", "/projects/"+project+"/default", "", "", 200); got != "again" {
		t.Fatal(got)
	}
	call("POST", base+"/reset", owner, "", 200)
	if got := call("GET", local+"/"+id, reader, "", 200); got != before {
		t.Fatal(got, before)
	}
	if got := call("GET", "/projects/"+project+"/default", "", "", 200); got != "original" {
		t.Fatal(got)
	}
	call("GET", "/projects/"+project+"/standalone", "", "", 404)
	call("PUT", base+"/"+id, owner, active, 200)
	call("DELETE", base+"/"+id, owner, "", 200)
	call("GET", base+"/"+id, reader, "", 404)
	call("POST", local+"/reset", owner, "", 200)
	if got := call("GET", local+"/"+id, reader, "", 200); got != before {
		t.Fatal(got, before)
	}
	call("DELETE", base+"/"+id, owner, "", 200)
	call("POST", base+"/reset", owner, "", 200)
	call("GET", base+"/"+id, reader, "", 404)
}

func checkMappingSave(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	local := "/api/v1/projects/" + project + "/mappings"
	id := uuid.NewString()
	saved := `{"id":"` + id + `","request":{"urlPath":"/saved"},"response":{"body":"old"}}`
	call("POST", base, owner, saved, 201)
	changed := `{"persistent":false,"request":{"urlPath":"/saved"},"response":{"body":"changed"}}`
	call("PUT", base+"/"+id, owner, changed, 200)
	call("POST", base, owner, strings.Replace(changed, "/saved", "/new", 1), 201)
	call("POST", base+"/save", "", "", 401)
	call("POST", base+"/save", reader, "", 403)
	call("POST", base+"/save", owner, "{}", 400)
	call("POST", base+"/save?name=one", owner, "", 400)
	call("POST", "/api/v1/projects/2147483647/mappings/save", owner, "", 404)
	if got := call("GET", base, reader, "", 200); strings.Count(got, `"persistent":false`) != 2 {
		t.Fatal(got)
	}
	call("POST", local+"/save", owner, "", 200)
	call("POST", base+"/save", owner, "", 200)
	call("POST", base+"/reset", owner, "", 200)
	if got := call("GET", base, reader, "", 200); strings.Count(got, `"persistent":true`) != 2 || !strings.Contains(got, id) {
		t.Fatal(got)
	}
	for _, path := range []string{"/saved", "/new"} {
		if body := call("GET", "/projects/"+project+path, "", "", 200); body != "changed" {
			t.Fatal(body)
		}
	}
	call("PUT", base+"/"+id, owner, strings.Replace(changed, "changed", "discard", 1), 200)
	call("POST", base+"/reset", owner, "", 200)
	if body := call("GET", "/projects/"+project+"/saved", "", "", 200); body != "changed" {
		t.Fatal(body)
	}
	call("DELETE", base, owner, "", 200)
}

func checkTemporaryImport(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + project + "/mappings"
	path := base + "/import"
	id := uuid.NewString()
	original := `{"id":"` + id + `","request":{"urlPath":"/one"},"response":{"body":"original"}}`
	call("POST", base, owner, original, 201)
	active := `{"id":"` + id + `","persistent":false,"request":{"urlPath":"/one"},"response":{"body":"temporary"}}`
	extra := `{"persistent":false,"request":{"urlPath":"/extra"},"response":{"body":"new"}}`
	keep := `{"persistent":true,"request":{"urlPath":"/keep"},"response":{"body":"keep"}}`
	batch := `{"mappings":[` + active + "," + extra + "," + keep + `]}`
	call("POST", path, owner, batch, 200)
	page := call("GET", base, reader, "", 200)
	if strings.Count(page, `"persistent":false`) != 2 || strings.Count(page, `"persistent":true`) != 1 {
		t.Fatal(page)
	}
	call("POST", path, owner, page, 200)
	call("POST", path, owner, `{"importOptions":{"duplicatePolicy":"IGNORE"},"mappings":[`+original+`]}`, 200)
	if got := call("GET", "/projects/"+project+"/one", "", "", 200); got != "temporary" {
		t.Fatal(got)
	}
	call("POST", path, owner, `{"mappings":[`+original+","+keep+`]}`, 409)
	if got := call("GET", base, reader, "", 200); got != page {
		t.Fatal("failed import changed persistence", got)
	}
	call("POST", base+"/reset", owner, "", 200)
	if got := call("GET", "/projects/"+project+"/one", "", "", 200); got != "original" {
		t.Fatal(got)
	}
	call("GET", "/projects/"+project+"/extra", "", "", 404)
	call("GET", "/projects/"+project+"/keep", "", "", 200)
	call("POST", path, owner, `{"mappings":[`+active+`]}`, 200)
	call("POST", path, owner, `{"mappings":[`+strings.Replace(original, "original", "permanent", 1)+`]}`, 200)
	call("POST", base+"/reset", owner, "", 200)
	if got := call("GET", "/projects/"+project+"/one", "", "", 200); got != "permanent" {
		t.Fatal(got)
	}
	call("DELETE", base, owner, "", 200)
}

func checkTemporaryTransfer(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/projects/" + project
	payload := `{"name":"portable","persistent":false,"request":{"urlPath":"/portable"},"response":{"body":"one"}}`
	call("POST", base+"/wiremock", owner, payload, 200)
	bundle := call("GET", base+"/wiremock", reader, "", 200)
	if !strings.Contains(bundle, `"persistent":false`) || strings.Contains(bundle, `"uuid"`) {
		t.Fatal(bundle)
	}
	call("POST", base+"/mappings/reset", owner, "", 200)
	call("GET", "/projects/"+project+"/portable", "", "", 404)
	call("POST", base+"/wiremock", owner, bundle, 200)
	if got := call("GET", base+"/wiremock", reader, "", 200); got != bundle {
		t.Fatal(got, bundle)
	}
	call("POST", base+"/mappings/save", owner, "", 200)
	if got := call("GET", base+"/wiremock", reader, "", 200); strings.Contains(got, `"persistent"`) {
		t.Fatal(got)
	}
	call("DELETE", base+"/mappings", owner, "", 200)
}

func checkTemporaryContract(t *testing.T, call mappingCall, owner, reader, project string) {
	t.Helper()
	base := "/api/v1/projects/" + project
	mappings := base + "/mappings"
	contract := base + "/openapi-contract"
	spec := `{"openapi":"3.0.3","info":{"title":"Test","version":"1"},"paths":{"/blocked":{"get":{"responses":{"200":{"$ref":"#/components/responses/Shared"}}}}},"components":{"responses":{"Shared":{"description":"shared"}}}}`
	call("PUT", contract+"?generateDocument=true&mode=soft", owner, spec, 204)
	read := func() string { return call("GET", contract, owner, "", 200) }
	original := read()
	create := func(path, body string) string {
		t.Helper()
		id := uuid.NewString()
		call("POST", mappings, owner, `{"persistent":false,"uuid":"`+id+`","request":{"method":"GET","urlPath":"`+path+`"},"response":{"body":"`+body+`"}}`, 201)
		return id
	}
	create("/preview", "unpublished")
	if got := read(); got != original {
		t.Fatal("published temporary example", got)
	}
	call("POST", mappings+"/reset", owner, "", 200)
	if got := read(); got != original {
		t.Fatal(got)
	}
	create("/first", "saved-one")
	create("/second", "saved-two")
	blocked := create("/blocked", "never published")
	call("POST", mappings+"/save", owner, "", 409)
	if got := read(); got != original {
		t.Fatal("partial contract update", got)
	}
	if got := call("GET", mappings, reader, "", 200); strings.Count(got, `"persistent":false`) != 3 {
		t.Fatal(got)
	}
	call("DELETE", mappings+"/"+blocked, owner, "", 200)
	call("POST", mappings+"/save", owner, "", 200)
	got := read()
	if !strings.Contains(got, "saved-one") || !strings.Contains(got, "saved-two") || strings.Contains(got, "never published") {
		t.Fatal(got)
	}
	call("DELETE", contract, owner, "", 204)
	call("DELETE", mappings, owner, "", 200)
}
