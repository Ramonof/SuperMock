package app

import (
	"encoding/json"
	"strings"
	"testing"

	"SuperStub/internal/domain/models"
)

const catalogueAPI = "/api/v1/api-templates"

type workspaceCall func(method, path, token, body string, status int) string

func checkCatalogue(t *testing.T, call workspaceCall, owner, reader, slug string) {
	t.Helper()
	snapshot := func() models.TemplateCatalogue {
		t.Helper()
		var view models.TemplateCatalogue
		if err := json.Unmarshal([]byte(call("GET", catalogueAPI, reader, "", 200)), &view); err != nil {
			t.Fatal(err)
		}
		return view
	}
	initial := snapshot()
	if len(initial.Templates) != 0 {
		t.Fatal("unexpected workspace data", initial)
	}
	const template = `{"type":"Unstructured","name":"Demo","slug":"SLUG","mappings":[{"request":{"urlPath":"/demo","method":"GET"},"response":{"status":200,"body":"ready"}}]}`
	raw := strings.Replace(template, "SLUG", slug, 1)
	payload := `{"templates":[` + raw + `],"prune":true`
	syncPath := catalogueAPI + "/sync"
	call("GET", catalogueAPI, "", "", 401)
	if owner != reader {
		call("POST", syncPath, reader, payload+`,"dryRun":true}`, 403)
	}
	call("POST", syncPath, owner, payload+"}", 428)
	var plan models.TemplatePlan
	if err := json.Unmarshal([]byte(call("POST", syncPath, owner, payload+`,"dryRun":true}`, 200)), &plan); err != nil || len(plan.Actions) != 1 || plan.Actions[0].Action != "create" || plan.Revision != initial.Revision {
		t.Fatal(plan, err)
	}
	if len(snapshot().Templates) != 0 {
		t.Fatal("preview changed catalogue")
	}
	publish := payload + `,"revision":"` + plan.Revision + `"}`
	call("POST", syncPath, owner, publish, 200)
	call("POST", syncPath, owner, publish, 412)
	saved := snapshot()
	if len(saved.Templates) != 1 || saved.Templates[0].Slug != slug || saved.Revision == initial.Revision {
		t.Fatal(saved)
	}
	if !strings.Contains(call("GET", catalogueAPI+"/"+slug, reader, "", 200), "ready") {
		t.Fatal("missing template body")
	}
	call("GET", catalogueAPI+"/absent", reader, "", 404)
	call("POST", syncPath, owner, `{"revision":"`+saved.Revision+`","templates":[`+raw+`,{}],"prune":true}`, 400)
	if snapshot().Revision != saved.Revision {
		t.Fatal("bad template published")
	}
}
