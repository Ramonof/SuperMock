package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func checkImportJobs(t *testing.T, router http.Handler, call mappingCall, owner, reader, project string) {
	t.Helper()
	const id = "e4b35310-4b84-48f4-adbc-ab069990582e"
	const first = `{"id":"` + id + `","request":{"method":"GET","urlPath":"/jobs-first"},"response":{"body":"first"}}`
	base := "/api/v1/mock-apis/" + project
	path := base + "/imports"
	call("POST", path, reader, first, 403)
	got := call("POST", path, owner, first, 200)
	if strings.TrimSpace(got) != `{"mappings":[{"id":"`+id+`"}]}` {
		t.Fatal(got)
	}
	call("GET", base+"/mappings/"+id, reader, "", 200)
	type result struct {
		Job struct {
			ID, Status, Elapsed string
			Links               map[string]string
			Outcome             struct {
				Mappings []struct{ ID string }
				Errors   []struct{ Title, Detail string }
			}
		}
	}
	run := func(raw string, options ...string) result {
		t.Helper()
		var buf bytes.Buffer
		form := multipart.NewWriter(&buf)
		config := `{"import":{"syncTimeout":"PT0S"`
		for _, opt := range options {
			config += "," + opt
		}
		if err := form.WriteField("config", config+"}}"); err != nil {
			t.Fatal(err)
		}
		file, err := form.CreateFormFile("file", "import.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = file.Write([]byte(raw)); err != nil {
			t.Fatal(err)
		}
		if err = form.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", path, &buf)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		var initial result
		if rec.Code != 202 || json.Unmarshal(rec.Body.Bytes(), &initial) != nil || initial.Job.Status != "RUNNING" {
			t.Fatal(rec.Code, rec.Body.String())
		}
		link := initial.Job.Links["self"]
		if _, err := uuid.Parse(initial.Job.ID); err != nil || link != base+"/jobs/"+initial.Job.ID || rec.Header().Get("Location") != link {
			t.Fatal(initial)
		}
		call("GET", link, "", "", 401)
		call("GET", "/api/v1/mock-apis/987654/jobs/"+initial.Job.ID, owner, "", 404)
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			raw := call("GET", link, reader, "", 200)
			var res result
			if json.Unmarshal([]byte(raw), &res) != nil || res.Job.ID != initial.Job.ID {
				t.Fatal(raw)
			}
			if res.Job.Status != "RUNNING" {
				return res
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("import still running")
		return result{}
	}
	done := run(`{"request":{"method":"GET","urlPath":"/jobs-next"},"response":{"body":"second"}}`)
	if done.Job.Status != "COMPLETE" || len(done.Job.Outcome.Mappings) != 1 || done.Job.Elapsed == "" {
		t.Fatal(done)
	}
	newID := done.Job.Outcome.Mappings[0].ID
	exported := call("GET", base+"/mappings", reader, "", 200)
	reloaded := run(exported)
	if reloaded.Job.Status != "COMPLETE" || len(reloaded.Job.Outcome.Mappings) != 2 {
		t.Fatal(reloaded)
	}
	if got := call("GET", base+"/mappings", reader, "", 200); got != exported {
		t.Fatal("mapping identities or contents changed during reimport", got)
	}
	call("GET", base+"/mappings/"+newID, reader, "", 200)
	if raw := call("GET", "/projects/"+project+"/jobs-next", "", "", 200); raw != "second" {
		t.Fatal(raw)
	}
	conflict := `{"mappings":[` + strings.Replace(first, `"first"`, `"partial"`, 1) + `,{"name":"different","request":{"method":"GET","urlPath":"/jobs-next"},"response":{"body":"conflict"}}]}`
	var immediate result
	if err := json.Unmarshal([]byte(call("POST", path, owner, conflict, 400)), &immediate.Job.Outcome); err != nil || len(immediate.Job.Outcome.Errors) != 1 || immediate.Job.Outcome.Errors[0].Title == "" || immediate.Job.Outcome.Errors[0].Detail == "" {
		t.Fatal("incomplete import diagnostic", err, immediate)
	}
	failed := run(conflict)
	if failed.Job.Status != "ERROR" || len(failed.Job.Outcome.Errors) != 1 || failed.Job.Outcome.Errors[0] != immediate.Job.Outcome.Errors[0] || len(failed.Job.Outcome.Mappings) != 0 {
		t.Fatal(failed)
	}
	if raw := call("GET", "/projects/"+project+"/jobs-first", "", "", 200); raw != "first" {
		t.Fatal("partial import", raw)
	}
	transformed := run(`{"request":{"method":"GET","url":"/before?q=blue"},"response":{"body":"after"}}`, `"stubTemplateTransformationRules":[{"template":{"request":{"urlPath":"/after","queryParameters":{"q":{"equalTo":"{{recordedValue}}"}}}}}]`)
	if transformed.Job.Status != "COMPLETE" {
		t.Fatal(transformed)
	}
	call("GET", "/projects/"+project+"/before?q=blue", "", "", 404)
	call("GET", "/projects/"+project+"/after?q=red", "", "", 404)
	if got := call("GET", "/projects/"+project+"/after?q=blue", "", "", 200); got != "after" {
		t.Fatal(got)
	}
	next := strings.Replace(first, `"first"`, `"updated"`, 1)
	ignored := run(next, `"duplicatePolicy":"ignore"`)
	if ignored.Job.Status != "COMPLETE" || len(ignored.Job.Outcome.Mappings) != 0 {
		t.Fatal(ignored)
	}
	if got := call("GET", "/projects/"+project+"/jobs-first", "", "", 200); got != "first" {
		t.Fatal(got)
	}
	updated := run(next, `"duplicatePolicy":"overwrite"`)
	if updated.Job.Status != "COMPLETE" || len(updated.Job.Outcome.Mappings) != 1 || updated.Job.Outcome.Mappings[0].ID != id {
		t.Fatal(updated)
	}
	if got := call("GET", "/projects/"+project+"/jobs-first", "", "", 200); got != "updated" {
		t.Fatal(got)
	}
	added := run(first, `"duplicatePolicy":"create_new"`)
	if added.Job.Status != "COMPLETE" || len(added.Job.Outcome.Mappings) != 1 || added.Job.Outcome.Mappings[0].ID == id {
		t.Fatal(added)
	}
	call("GET", base+"/mappings/"+added.Job.Outcome.Mappings[0].ID, reader, "", 200)
	if got := call("GET", "/projects/"+project+"/jobs-first", "", "", 200); got != "first" {
		t.Fatal(got)
	}
	steps := run(`{"mappings":[{"request":{"urlPath":"/steps","method":"GET"},"response":{"body":"one"}},{"request":{"urlPath":"/steps","method":"GET"},"response":{"body":"two"}}]}`, `"duplicatePolicy":"create_scenarios"`)
	if steps.Job.Status != "COMPLETE" || len(steps.Job.Outcome.Mappings) != 2 {
		t.Fatal(steps)
	}
	for i, body := range []string{"one", "two"} {
		call("GET", base+"/mappings/"+steps.Job.Outcome.Mappings[i].ID, reader, "", 200)
		if got := call("GET", "/projects/"+project+"/steps", "", "", 200); got != body {
			t.Fatal(got)
		}
	}
	call("DELETE", base+"/mappings", owner, "", 200)
}
