package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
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
	const source = catalogueAPI + "/builtin.jira-cloud"
	call("GET", source, "", "", 401)
	call("GET", catalogueAPI+"/builtin.unknown", reader, "", 404)
	var mixed models.TemplateCatalogue
	if err := json.Unmarshal([]byte(call("GET", catalogueAPI+"?includeBuiltins=true", reader, "", 200)), &mixed); err != nil || mixed.Revision != initial.Revision || len(mixed.Templates) == 0 {
		t.Fatal(err, mixed)
	}
	var selected models.TemplateSummary
	for _, entry := range mixed.Templates {
		if entry.Slug == "builtin.jira-cloud" {
			selected = entry
		}
	}
	if selected.Count != 3 || len(selected.Digest) != 64 {
		t.Fatal(selected)
	}
	if got := call("GET", source+"/preview", reader, "", 200); !strings.Contains(got, selected.Digest) || strings.Contains(got, "Alex Morgan") {
		t.Fatal(got)
	}
	call("POST", source+"/projects?name=jira", reader, `{"digest":"outdated"}`, 412)
	created := call("POST", source+"/projects?name=jira", reader, `{"digest":"`+selected.Digest+`"}`, 201)
	var jira struct{ ID, Imported int }
	if json.Unmarshal([]byte(created), &jira) != nil || jira.ID < 1 || jira.Imported != 3 {
		t.Fatal(created)
	}
	id := strconv.Itoa(jira.ID)
	if got := call("GET", "/projects/"+id+"/rest/api/3/issue/DEMO-1", "", "", 200); !strings.Contains(got, "In Progress") {
		t.Fatal(got)
	}
	if got := call("GET", "/api/v1/projects/"+id+"/openapi-contract", reader, "", 200); !strings.Contains(got, "Jira Cloud Platform") {
		t.Fatal(got)
	}
	call("DELETE", "/api/v1/mock-apis/"+id, reader, "", 204)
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
	preview := call("GET", catalogueAPI+"/"+slug+"/preview", reader, "", 200)
	if strings.Contains(preview, "ready") || !strings.Contains(preview, `"url":"/demo"`) || !strings.Contains(preview, saved.Templates[0].Digest) {
		t.Fatal(preview)
	}
	call("GET", catalogueAPI+"/absent", reader, "", 404)
	call("POST", syncPath, owner, `{"revision":"`+saved.Revision+`","templates":[`+raw+`,{}],"prune":true}`, 400)
	if snapshot().Revision != saved.Revision {
		t.Fatal("bad template published")
	}
}

func checkTemplateProject(t *testing.T, call workspaceCall, owner, member string) {
	t.Helper()
	const contract = "openapi: 3.0.3\ninfo: {title: Demo, version: '1'}\npaths:\n  /demo:\n    get:\n      responses:\n        '200': {description: OK}\n"
	item := models.APITemplate{
		TemplateMetadata: models.TemplateMetadata{Slug: "rest-demo", Name: "Demo", Type: "REST"},
		OpenAPI:          contract, Mappings: []json.RawMessage{json.RawMessage(`{"request":{"method":"GET","urlPath":"/demo"},"response":{"body":"from template"}}`)},
	}
	sync := func(items []models.APITemplate, prune bool) {
		t.Helper()
		var view models.TemplateCatalogue
		if err := json.Unmarshal([]byte(call("GET", catalogueAPI, owner, "", 200)), &view); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(models.TemplateSync{Templates: items, Prune: prune, Revision: view.Revision})
		if err != nil {
			t.Fatal(err)
		}
		call("POST", catalogueAPI+"/sync", owner, string(raw), 200)
	}
	sync([]models.APITemplate{item}, false)
	const path = catalogueAPI + "/rest-demo/projects"
	call("POST", path, member, "", 400)
	call("POST", path+"?name=example&name=second", member, "", 400)
	call("POST", catalogueAPI+"/absent/projects?name=example", member, "", 404)
	call("POST", path+"?name=example", member, `{"digest":"stale"}`, 412)
	call("POST", path+"?name=example", member, `{"digest":""}`, 400)
	var summary models.TemplateSummary
	if err := json.Unmarshal([]byte(call("GET", catalogueAPI+"/rest-demo/preview", member, "", 200)), &summary); err != nil {
		t.Fatal(err)
	}
	instantiate := func(hostname string, status int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"digest": summary.Digest, "hostname": hostname})
		return call("POST", path+"?name=example", member, string(body), status)
	}
	instantiate("bad.host", 400)
	instantiate("team", 409)
	var created struct {
		ID, Imported int
		Name         string
	}
	if err := json.Unmarshal([]byte(instantiate("My-Demo", 201)), &created); err != nil || created.ID < 1 || created.Imported != 1 || created.Name != "example" {
		t.Fatal(created, err)
	}
	id := strconv.Itoa(created.ID)
	if got := call("GET", "http://my-demo.mock.localhost/demo", "", "", 200); got != "from template" {
		t.Fatal(got)
	}
	if got := call("GET", "/api/v1/projects/"+id+"/openapi-contract", member, "", 200); got != contract {
		t.Fatal(got)
	}
	if got := call("GET", "/projects/"+id+"/demo", "", "", 200); got != "from template" {
		t.Fatal(got)
	}
	var keep models.APITemplate
	if err := json.Unmarshal([]byte(call("GET", catalogueAPI+"/shared-template", owner, "", 200)), &keep); err != nil {
		t.Fatal(err)
	}
	sync([]models.APITemplate{keep}, true)
	call("GET", catalogueAPI+"/rest-demo", member, "", 404)
	if got := call("GET", "/projects/"+id+"/demo", "", "", 200); got != "from template" {
		t.Fatal("removed template changed project", got)
	}
	call("DELETE", "/api/v1/mock-apis/"+id, member, "", 204)
}

func checkTemplateVersion(t *testing.T, router http.Handler, token string) {
	t.Helper()
	const path = catalogueAPI + "/shared-template"
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	tag := w.Header().Get("ETag")
	if w.Code != 200 || len(tag) != 66 {
		t.Fatal(w.Code, tag)
	}
	for _, test := range []struct {
		tag    string
		status int
	}{{`"old"`, 412}, {tag, 201}} {
		req := httptest.NewRequest("POST", path+"/projects?name=pinned", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("If-Match", test.tag)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != test.status {
			t.Fatal(test.tag, rec.Code, rec.Body.String())
		}
	}
}

func checkStripeProjects(t *testing.T, call workspaceCall, reader string, router http.Handler) {
	postForm := func(path, body string) string {
		t.Helper()
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("POST %s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	t.Helper()
	const source = catalogueAPI + "/builtin.stripe"
	var summary models.TemplateSummary
	if err := json.Unmarshal([]byte(call("GET", source+"/preview", reader, "", 200)), &summary); err != nil || summary.Count < 9 {
		t.Fatal(summary, err)
	}
	create := func(name string) string {
		t.Helper()
		raw := call("POST", source+"/projects?name="+name, reader, `{"digest":"`+summary.Digest+`"}`, 201)
		var project struct{ ID, Imported int }
		if json.Unmarshal([]byte(raw), &project) != nil || project.Imported != summary.Count || project.ID < 1 {
			t.Fatal(raw)
		}
		return strconv.Itoa(project.ID)
	}
	first, second := create("billing-one"), create("billing-two")
	checkStripePayments(t, router, "/projects/"+first+"/v1/")
	path := "/projects/" + first + "/v1/customers"
	raw := postForm(path, "name=Alice&metadata[order]=A1")
	var customer struct{ ID string }
	if json.Unmarshal([]byte(raw), &customer) != nil || !strings.HasPrefix(customer.ID, "cus_") {
		t.Fatal(raw)
	}
	full := path + "/" + customer.ID
	call("GET", "/projects/"+second+"/v1/customers/"+customer.ID, "", "", 404)
	postForm(full, "metadata%5Bstatus%5D=approved")
	var stored struct {
		Name     string
		Metadata map[string]string
	}
	if err := json.Unmarshal([]byte(call("GET", full, "", "", 200)), &stored); err != nil || stored.Name != "Alice" || stored.Metadata["order"] != "A1" || stored.Metadata["status"] != "approved" {
		t.Fatal(stored, err)
	}
	if got := call("GET", path, "", "", 200); !strings.Contains(got, customer.ID) {
		t.Fatal(got)
	}
	call("DELETE", full, "", "", 200)
	var deleted struct{ Deleted bool }
	if json.Unmarshal([]byte(call("GET", full, "", "", 200)), &deleted) != nil || !deleted.Deleted {
		t.Fatal("missing deletion marker")
	}
	for _, id := range []string{first, second} {
		call("DELETE", "/api/v1/mock-apis/"+id, reader, "", 204)
	}
}

func checkStripePayments(t *testing.T, router http.Handler, base string) {
	t.Helper()
	call := func(method, path, form string, status int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(method, base+path, strings.NewReader(form))
		if method == "POST" {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var result map[string]any
		if w.Code != status || json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
		return result
	}
	disputed := call("POST", "payment_intents", "amount=550&currency=gbp&confirm=true&payment_method=pm_card_createDispute", 200)
	disputes := call("GET", "disputes", "", 200)["data"].([]any)
	if len(disputes) != 1 {
		t.Fatal(disputes)
	}
	dispute := call("GET", "disputes/"+disputes[0].(map[string]any)["id"].(string), "", 200)
	if dispute["status"] != "needs_response" || dispute["charge"] != disputed["latest_charge"] || dispute["payment_intent"] != disputed["id"] {
		t.Fatal(dispute)
	}
	flagged := call("POST", "payment_intents", "amount=650&currency=gbp&confirm=true&payment_method=pm_card_riskLevelElevated", 200)
	review := call("GET", "reviews/"+flagged["review"].(string), "", 200)
	if review["open"] != true || review["charge"] != flagged["latest_charge"] || review["payment_intent"] != flagged["id"] {
		t.Fatal(review)
	}
	challenge := call("POST", "payment_intents", "amount=555&currency=gbp&confirm=true&payment_method=pm_card_threeDSecure2Required", 200)
	if challenge["status"] != "requires_action" || challenge["latest_charge"] != nil {
		t.Fatal(challenge)
	}
	canceled := call("POST", "payment_intents/"+challenge["id"].(string)+"/cancel", "", 200)
	if canceled["next_action"] != nil || canceled["status"] != "canceled" {
		t.Fatal(canceled)
	}
	declined := call("POST", "payment_intents", "amount=1000&currency=usd&payment_method=pm_card_chargeDeclinedInsufficientFunds&confirm=true", 402)
	issue := declined["error"].(map[string]any)
	if issue["decline_code"] != "insufficient_funds" {
		t.Fatal(issue)
	}
	retryID := issue["payment_intent"].(map[string]any)["id"].(string)
	if got := call("POST", "payment_intents/"+retryID+"/confirm", "payment_method=pm_card_visa", 200); got["status"] != "succeeded" || got["last_payment_error"] != nil {
		t.Fatal(got)
	}
	pending := call("POST", "payment_intents", "amount=1234&currency=usd", 200)
	cancel := "payment_intents/" + pending["id"].(string) + "/cancel"
	if got := call("POST", cancel, "cancellation_reason=duplicate", 200); got["status"] != "canceled" || got["cancellation_reason"] != "duplicate" {
		t.Fatal(got)
	}
	call("POST", cancel, "", 400)
	manual := call("POST", "payment_intents", "amount=1099&currency=usd&capture_method=manual&payment_method=pm_card_visa&confirm=true", 200)
	capture := "payment_intents/" + manual["id"].(string) + "/capture"
	call("POST", capture, "amount_to_capture=1100", 400)
	if got := call("POST", capture, "amount_to_capture=600", 200); got["amount_received"] != 600.0 {
		t.Fatal(got)
	}
	if got := call("GET", "charges/"+manual["latest_charge"].(string), "", 200); got["amount_captured"] != 600.0 {
		t.Fatal(got)
	}
	created := call("POST", "payment_intents", "amount=1099&currency=usd", 200)
	id := created["id"].(string)
	intent := call("POST", "payment_intents/"+id+"/confirm", "payment_method=pm_card_visa", 200)
	charge := intent["latest_charge"].(string)
	call("POST", "payment_intents/"+id+"/confirm", "payment_method=pm_card_visa", 400)
	if got := call("GET", "charges/"+charge, "", 200); got["payment_intent"] != id || got["amount_captured"] != 1099.0 {
		t.Fatal(got)
	}
	if got := call("GET", "payment_intents/"+id, "", 200); got["latest_charge"] != charge || got["status"] != "succeeded" {
		t.Fatal(got)
	}
	partial := call("POST", "refunds", "charge="+charge+"&amount=400", 200)
	if got := call("GET", "refunds/"+partial["id"].(string), "", 200); got["amount"] != 400.0 || got["payment_intent"] != id {
		t.Fatal(got)
	}
	call("POST", "refunds", "payment_intent="+id+"&amount=700", 400)
	if got := call("POST", "refunds", "payment_intent="+id, 200); got["amount"] != 699.0 {
		t.Fatal(got)
	}
	if got := call("GET", "charges/"+charge, "", 200); got["amount_refunded"] != 1099.0 || got["refunded"] != true {
		t.Fatal(got)
	}
}

// Verify the embedded OpenAPI and mappings survive catalogue creation,
// PostgreSQL persistence and routing in both kinds of workspace.
func checkProviderProjects(t *testing.T, call workspaceCall, reader string, router http.Handler) {
	t.Helper()
	for _, tc := range []struct {
		slug, path, body, want string
		status                 int
	}{
		{"openai", "/v1/responses", `{"input":"hello","stream":true}`, "event: response.completed", 200},
		{"anthropic", "/v1/messages", `{"messages":[{"role":"user","content":"hello"}]}`, "end_turn", 200},
		{"gemini", "/v1beta/models/gemini-2.5-flash:generateContent", `{"contents":[{"parts":[{"text":"Hello"}]}]}`, "SuperMock!", 200},
		{"github", "/repos/example/app/issues", `{"title":"Check storage"}`, "Check storage", 201},
		{"okta", "/api/v1/users", `{"profile":{"email":"alex@example.org","login":"alex@example.org"}}`, "alex@example.org", 200},
	} {
		source := catalogueAPI + "/builtin." + tc.slug
		var s models.TemplateSummary
		if err := json.Unmarshal([]byte(call("GET", source+"/preview", reader, "", 200)), &s); err != nil || s.Count == 0 || s.Digest == "" {
			t.Fatal(tc.slug, s, err)
		}
		raw := call("POST", source+"/projects?name=provider-"+tc.slug, reader, `{"digest":"`+s.Digest+`"}`, 201)
		var created struct{ ID, Imported int }
		if err := json.Unmarshal([]byte(raw), &created); err != nil || created.ID < 1 || created.Imported != s.Count {
			t.Fatal(tc.slug, raw, err)
		}
		id := strconv.Itoa(created.ID)
		path := "/projects/" + id + tc.path
		req := httptest.NewRequest("POST", path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) {
			t.Fatal(tc.slug, w.Code, w.Body.String())
		}
		if tc.slug == "github" || tc.slug == "okta" {
			if got := call("GET", path, "", "", 200); !strings.Contains(got, tc.want) {
				t.Fatal(tc.slug, got)
			}
		}
		call("DELETE", "/api/v1/mock-apis/"+id, reader, "", 204)
	}
}
