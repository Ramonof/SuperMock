package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const jobMappingExample = `{"request":{"method":"GET","urlPath":"/import"},"response":{"status":200,"body":"ok"}}`

type jobStore struct {
	testStore
	save func(context.Context, []models.RestStub) error
}

func (s *jobStore) ImportMappings(ctx context.Context, project int, rows []models.RestStub, ignore, remove bool) error {
	if project != 7 || ignore || remove {
		return errors.New("unexpected arguments")
	}
	return s.save(ctx, rows)
}

func testImportJobs(save func(context.Context, []models.RestStub) error) *importJobs {
	store := &jobStore{save: save}
	return &importJobs{service: New(nil, store, store, nil, nil), jobs: make(map[string]*importJob)}
}

func uploadImport(t *testing.T, pairs ...string) *http.Request {
	t.Helper()
	var data bytes.Buffer
	m := multipart.NewWriter(&data)
	for i := 0; i < len(pairs); i += 2 {
		if err := m.WriteField(pairs[i], pairs[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/imports", &data)
	req.Header.Set("Content-Type", m.FormDataContentType())
	return mux.SetURLVars(req, map[string]string{"project_id": "7"})
}

func TestImportJobWaitConfiguration(t *testing.T) {
	for text, want := range map[string]time.Duration{"PT0S": 0, "PT1H2M3.125S": time.Hour + 2*time.Minute + 3125*time.Millisecond, "PT0.000000001S": 1, "PT4M": 4 * time.Minute} {
		in, err := readImportInput(httptest.NewRecorder(), uploadImport(t, "config", `{"import":{"syncTimeout":"`+text+`"}}`, "file", jobMappingExample))
		if err != nil || in.wait != want || string(in.file) != jobMappingExample {
			t.Fatal(text, in.wait, err)
		}
	}
	in, err := readImportInput(httptest.NewRecorder(), uploadImport(t, "file", jobMappingExample))
	if err != nil || in.wait != 3*time.Second {
		t.Fatal(err, in.wait)
	}
	for _, config := range []string{`{"import":{"syncTimeout":"PT"}}`, `{"import":{"syncTimeout":"PT-1S"}}`, `{"import":{"syncTimeout":"3s"}}`, `{"import":{"syncTimeout":null}}`, `{"import":{"syncTimeout":"PT0S","syncTimeout":"PT3S"}}`, `{"import":{"deleteAllNotInImport":true}}`, `{}`, `null`} {
		if _, err := readImportInput(httptest.NewRecorder(), uploadImport(t, "config", config, "file", "a")); err == nil {
			t.Fatal(config)
		}
	}
	for _, parts := range [][]string{{"file", "x", "file", "y"}, {"config", "{}"}, {"unexpected", "x"}, {"file", "x", "config", "{}", "config", "{}"}} {
		if _, err := readImportInput(httptest.NewRecorder(), uploadImport(t, parts...)); err == nil {
			t.Fatal(parts)
		}
	}
}

func TestImportJobPollingAndCancellation(t *testing.T) {
	for _, timeout := range []string{"PT0S", "PT0.002S"} {
		t.Run(timeout, func(t *testing.T) {
			release := make(chan struct{})
			jobs := testImportJobs(func(ctx context.Context, rows []models.RestStub) error {
				<-release
				if len(rows) != 1 || rows[0].ProjectId != 7 || rows[0].ResponseBody != "ok" {
					return storage.ErrConflict
				}
				return ctx.Err()
			})
			req := uploadImport(t, "file", jobMappingExample, "config", `{"import":{"syncTimeout":"`+timeout+`"}}`)
			ctx, cancel := context.WithCancel(req.Context())
			defer cancel()
			req = req.WithContext(ctx)
			rec := httptest.NewRecorder()
			jobs.submit(rec, req)
			cancel()
			var result struct{ Job importJob }
			if rec.Code != 202 || json.Unmarshal(rec.Body.Bytes(), &result) != nil || result.Job.Status != "RUNNING" || result.Job.Type != "multi-import" || result.Job.Links["self"] != rec.Header().Get("Location") || result.Job.Started.IsZero() {
				t.Fatal(rec)
			}
			id := result.Job.ID
			poll := func(project string, want int) importJob {
				t.Helper()
				r := mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"project_id": project, "job_id": id})
				w := httptest.NewRecorder()
				jobs.get(w, r)
				var out struct{ Job importJob }
				if w.Code != want || want == 200 && json.Unmarshal(w.Body.Bytes(), &out) != nil {
					t.Fatal(w)
				}
				return out.Job
			}
			poll("8", 404)
			if j := poll("7", 200); j.Status != "RUNNING" || j.Finished != nil || j.Outcome != nil {
				t.Fatal(j)
			}
			close(release)
			select {
			case <-jobs.jobs[id].done:
			case <-time.After(2 * time.Second):
				t.Fatal("job did not finish")
			}
			j := poll("7", 200)
			if j.Status != "COMPLETE" || j.Finished == nil || j.Finished.Before(j.Started) || !importTimeout.MatchString(j.Elapsed) || j.Outcome == nil {
				t.Fatal(j)
			}
			expired := time.Now().Add(-2 * importRetention)
			jobs.jobs[id].Finished = &expired
			poll("7", 404)
			jobs.begin(7)
			if jobs.jobs[id] != nil {
				t.Fatal("expired result still retained")
			}
		})
	}
}

func TestImportJobFailureAndLimits(t *testing.T) {
	jobs := testImportJobs(func(context.Context, []models.RestStub) error { return errors.New("private database diagnostic") })
	for _, tc := range []struct {
		body string
		code int
	}{
		{jobMappingExample, 500}, {`{"mappings":[]}`, 400}, {`{"request":{},"request":{},"response":{}}`, 400},
		{`{"request":{"url":"/"},"response":{"proxyBaseUrl":"https://denied.example"}}`, 400},
	} {
		w := httptest.NewRecorder()
		jobs.submit(w, uploadImport(t, "file", tc.body))
		if w.Code != tc.code || !strings.Contains(w.Body.String(), `"errors"`) || strings.Contains(w.Body.String(), "private database") {
			t.Fatal(w)
		}
	}
	for range maxActiveImports {
		if jobs.begin(7) == nil {
			t.Fatal("slot not released")
		}
	}
	w := httptest.NewRecorder()
	jobs.submit(w, uploadImport(t, "file", jobMappingExample))
	if w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatal(w)
	}
}

func TestImportJobFormats(t *testing.T) {
	for name, body := range map[string]string{
		"wiremock":   jobMappingExample,
		"bundle":     `{"mappings":[` + jobMappingExample + `]}`,
		"openapi":    "openapi: 3.0.0\npaths:\n  /hello:\n    get:\n      responses:\n        '200': {description: OK}\n",
		"swagger":    `{"swagger":"2.0","info":{"title":"api","version":"1"},"paths":{"/hello":{"get":{"responses":{"200":{"description":"OK"}}}}}}`,
		"mountebank": mbExample,
		"har":        `{"log":{"entries":[{"request":{"method":"GET","url":"https://example.org/path"},"response":{"status":200,"content":{"text":"ok"}}}]}}`,
		"postman":    `{"info":{"name":"a","schema":"https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},"item":[{"name":"a","request":{"method":"GET","url":"https://example.org/hello"},"response":[{"code":200,"body":"ok"}]}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			rows, err := (importInput{file: []byte(body)}).rows(7)
			if err != nil || len(rows) == 0 {
				t.Fatal(err, len(rows))
			}
			for _, r := range rows {
				if _, err := uuid.Parse(r.MappingUUID); err != nil || r.ProjectId != 7 {
					t.Fatal(r)
				}
			}
		})
	}
}

func TestImportJobTransformations(t *testing.T) {
	const payload = `{"mappings":[
 {"id":"eee9384e-9449-4d78-bfd8-7cfa5493d1ce","request":{"method":"GET","url":"/old?q=blue"},"response":{"status":201,"body":"ok"}},
 {"request":{"method":"POST","urlPath":"/other"},"response":{"status":200}}]}`
	const cfg = `{"import":{"stubTemplateTransformationRules":[
 {"filter":{"request":{"method":"GET"}},"template":{"request":{"urlPath":"/new","headers":{"X-Mode":{"equalTo":"first"}},"queryParameters":{"q":{"equalTo":"{{ recordedValue }}"}}}}},
 {"filter":{"request":{"urlPath":"/old"}},"template":{"request":{"headers":{"x-mode":{"equalTo":"last"}}}}}
 ]}}`
	var saved []models.RestStub
	jobs := testImportJobs(func(ctx context.Context, rows []models.RestStub) error { saved = rows; return nil })
	submit := func(data, config string, want int) {
		t.Helper()
		out := httptest.NewRecorder()
		jobs.submit(out, uploadImport(t, "file", data, "config", config))
		if out.Code != want {
			t.Fatal(out.Code, out.Body.String())
		}
	}
	submit(payload, cfg, 200)
	if len(saved) != 2 || saved[0].MappingUUID != "eee9384e-9449-4d78-bfd8-7cfa5493d1ce" || saved[0].Path != "/new" || saved[0].QueryParams != `{"q":"blue"}` || saved[0].ResponseStatus != 201 || saved[0].ResponseBody != "ok" || saved[1].Path != "/other" || saved[1].RequestConditions != nil {
		t.Fatal(saved)
	}
	if v := saved[0].RequestConditions.Headers["X-Mode"].EqualTo; v == nil || *v != "last" {
		t.Fatal(saved[0])
	}
	saved = nil
	submit(mbExample, cfg, 400)
	submit(jobMappingExample, cfg, 400)
	submit(payload, `{"import":{"stubTemplateTransformationRules":[]}}`, 400)
	submit(payload, `{"import":{"syncTimeout":"PT0S","SyncTimeout":"PT10S"}}`, 400)
	if saved != nil {
		t.Fatal("invalid transformation reached storage")
	}
}

func TestImportJobDuplicatePolicies(t *testing.T) {
	store := &captureStore{}
	jobs := &importJobs{service: New(nil, store, store, store, store), jobs: make(map[string]*importJob)}
	submit := func(body, policy string, code int) []string {
		t.Helper()
		w := httptest.NewRecorder()
		jobs.submit(w, uploadImport(t, "config", `{"import":{"duplicatePolicy":"`+policy+`"}}`, "file", body))
		if w.Code != code {
			t.Fatalf("%s: %d %s", policy, w.Code, w.Body.String())
		}
		if code != 200 {
			return nil
		}
		var result struct{ Mappings []struct{ ID string } }
		if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Mappings == nil {
			t.Fatal(w.Body.String())
		}
		var ids []string
		for _, m := range result.Mappings {
			if _, err := uuid.Parse(m.ID); err != nil {
				t.Fatal(m.ID)
			}
			ids = append(ids, m.ID)
		}
		return ids
	}
	const first = `{"name":"one","priority":1,"request":{"method":"GET","urlPath":"/x"},"response":{"body":"first"}}`
	const second = `{"name":"two","request":{"method":"GET","urlPath":"/x"},"response":{"body":"second"}}`
	submit(first, "", 400)
	submit(first, "invent", 400)
	submit(`{"request":{"method":"GET","urlPath":"/bad"},"response":{"body":"{{request.method}}","transformers":["response-template"]}}`, "overwrite", 400)
	submit(mbExample, "ignore", 400)
	if store.calls != 0 {
		t.Fatal(store.calls)
	}
	ids := submit(first, "ignore", 200)
	if len(ids) != 1 || len(store.stubs) != 1 || ids[0] != store.stubs[0].MappingUUID {
		t.Fatal(ids, store.stubs)
	}
	if ignored := submit(second, "ignore", 200); len(ignored) != 0 || store.stubs[0].ResponseBody != "first" {
		t.Fatal(ignored)
	}
	if changed := submit(second, "overwrite", 200); len(changed) != 1 || changed[0] != ids[0] || store.stubs[0].ResponseBody != "second" {
		t.Fatal(changed)
	}
	if created := submit(first, "create_new", 200); len(created) != 1 || created[0] != store.stubs[1].MappingUUID || created[0] == ids[0] || *store.stubs[0].Priority != 2 || *store.stubs[1].Priority != 1 {
		t.Fatal(created)
	}
	submit(second, "overwrite", 400)
	steps := submit(`{"mappings":[`+first+","+second+"]}", "create_scenarios", 200)
	if len(steps) != 2 || steps[0] == steps[1] || len(store.stubs) != 4 {
		t.Fatal(steps)
	}
	a, b := store.stubs[2].ScenarioRule(), store.stubs[3].ScenarioRule()
	if a == nil || b == nil || a.Name != b.Name || a.Next != b.Required || a.Next == "" {
		t.Fatal(a, b)
	}
}

func TestImportJobMappingPage(t *testing.T) {
	for _, meta := range []string{`{"total":1}`, `{"total":12}`} {
		rows, err := (importInput{file: []byte(`{"mappings":[` + jobMappingExample + `],"meta":` + meta + `}`)}).rows(7)
		if err != nil || len(rows) != 1 {
			t.Fatal(meta, err, rows)
		}
	}
	for _, meta := range []string{`null`, `{}`, `{"total":0}`, `{"total":1,"other":0}`, `{"total":-1}`, `{"total":"2"}`} {
		if _, err := (importInput{file: []byte(`{"mappings":[` + jobMappingExample + `],"meta":` + meta + `}`)}).rows(7); err == nil {
			t.Fatal(meta)
		}
	}
}

func TestImportJobJSONErrors(t *testing.T) {
	jobs := testImportJobs(func(context.Context, []models.RestStub) error { return storage.ErrConflict })
	for _, req := range []*http.Request{uploadImport(t, "file", jobMappingExample), uploadImport(t, "file", "invalid"), uploadImport(t, "file", "a", "file", "b"), uploadImport(t, "config", `{"import":{"syncTimeout":-1}}`, "file", "x")} {
		w := httptest.NewRecorder()
		jobs.submit(w, req)
		var got struct {
			Errors []struct{ Title, Detail string }
		}
		if w.Code != 400 || w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Errors) != 1 || got.Errors[0].Title == "" || got.Errors[0].Detail == "" {
			t.Fatal(w)
		}
	}
}
