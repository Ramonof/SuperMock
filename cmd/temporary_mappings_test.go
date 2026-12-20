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
