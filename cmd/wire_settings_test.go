package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func checkWireSettings(t *testing.T, call mappingCall, owner, reader, id string) {
	t.Helper()
	base := "/api/v1/mock-apis/" + id
	public := "/projects/" + id
	scenarios := base + "/scenarios"
	call("GET", scenarios, "", "", 401)
	call("GET", "/api/v1/mock-apis/2147483647/scenarios", owner, "", 404)
	call("GET", scenarios+"?detail=x&detail=summary", reader, "", 400)
	call("GET", scenarios+"?extra=1", owner, "", 400)
	call("OPTIONS", scenarios, reader, "", 204)
	if raw := call("GET", scenarios, reader, "", 200); strings.TrimSpace(raw) != `{"scenarios":[]}` {
		t.Fatal(raw)
	}
	var keys []string
	for _, body := range []string{
		`{"scenarioName":"Basket","requiredScenarioState":"Started","newScenarioState":"Full","request":{"method":"POST","urlPath":"/basket"},"response":{"status":201,"body":"saved"}}`,
		`{"scenarioName":"Basket","requiredScenarioState":"Full","request":{"method":"GET","urlPath":"/basket"},"response":{"body":"loaded"}}`,
	} {
		var row testMapping
		data := call("POST", base+"/mappings", owner, body, 201)
		if json.Unmarshal([]byte(data), &row) != nil || uuid.Validate(row.ID) != nil {
			t.Fatal(data)
		}
		keys = append(keys, row.ID)
	}
	var scenarioID string
	check := func(suffix, want string) {
		t.Helper()
		var result struct {
			Scenarios []struct {
				ID, Name, State string
				PossibleStates  []string
				Mappings        []testMapping
			}
		}
		raw := call("GET", scenarios+suffix, reader, "", 200)
		if json.Unmarshal([]byte(raw), &result) != nil || len(result.Scenarios) != 1 {
			t.Fatal(raw)
		}
		v := result.Scenarios[0]
		if uuid.Validate(v.ID) != nil || v.Name != "Basket" || v.State != want || strings.Join(v.PossibleStates, ",") != "Full,Started" || len(v.Mappings) != 2 || v.Mappings[0].ID != keys[0] || v.Mappings[1].ID != keys[1] {
			t.Fatal(raw)
		}
		if scenarioID != "" && v.ID != scenarioID {
			t.Fatal("scenario identity changed")
		}
		scenarioID = v.ID
	}
	check("", "Started")
	call("POST", public+"/basket", "", "", 201)
	check("?detail=full", "Full")
	if raw := call("GET", scenarios+"?detail=summary", reader, "", 200); strings.TrimSpace(raw) != `{"scenarios":[{"name":"Basket","state":"Full"}]}` {
		t.Fatal(raw)
	}
	if body := call("GET", public+"/basket", "", "", 200); body != "loaded" {
		t.Fatal(body)
	}
	checkWireStateReset(t, call, owner, reader, base, public, check)
	checkWireStateSettings(t, call, owner, reader, base, id)
	checkWireDelay(t, call, owner, reader, base, id)
	checkWireChaos(t, call, owner, reader, base, public, id)
	checkWireLimits(t, call, owner, reader, base, public, id)
	checkWireNamedLimit(t, call, owner, reader, base, id)
	checkWireContract(t, call, owner, reader, base, id)
	checkWireCertificate(t, call, owner, reader, base, id)
	checkWireDocument(t, call, owner, reader, base, public, id)
	for _, key := range keys {
		call("DELETE", base+"/mappings/"+key, owner, "", 200)
	}
}

func checkWireStateReset(t *testing.T, call mappingCall, owner, reader, base, public string, check func(string, string)) {
	t.Helper()
	post := `{"request":{"method":"POST","urlPath":"/seed"},"serveEventListeners":[{"name":"change-state","parameters":{"operations":[{"operation":"SET","context":"local","key":"flag","value":"ready"}]}}],"response":{"status":204}}`
	get := `{"request":{"method":"GET","urlPath":"/seed","customMatcher":{"name":"require-state","parameters":{"requirements":[{"context":"local","key":"flag","equalTo":"ready"}]}}},"response":{"body":"ready"}}`
	for _, body := range []string{post, get} {
		var row testMapping
		raw := call("POST", base+"/mappings", owner, body, 201)
		if json.Unmarshal([]byte(raw), &row) != nil || row.ID == "" {
			t.Fatal(raw)
		}
		defer call("DELETE", base+"/mappings/"+row.ID, owner, "", 200)
	}
	reset := base + "/scenarios/reset"
	call("POST", public+"/seed", "", "", 204)
	call("POST", reset, reader, "", 403)
	call("POST", reset+"?scope=project", owner, "", 400)
	call("POST", reset, owner, "{}", 400)
	call("GET", public+"/seed", "", "", 200)
	check("", "Full")
	call("POST", reset, owner, "", 200)
	check("", "Started")
	call("GET", public+"/seed", "", "", 404)
	if got := call("POST", base+"/requests/count", reader, `{"method":"POST","urlPath":"/seed"}`, 200); strings.TrimSpace(got) != `{"count":1}` {
		t.Fatal(got)
	}
	call("POST", public+"/basket", "", "", 201)
	check("", "Full")
	call("POST", reset, owner, "", 200)
}

func checkWireStateSettings(t *testing.T, call mappingCall, owner, reader, base, id string) {
	t.Helper()
	path := base + "/settings/state"
	local := "/api/v1/projects/" + id + "/scenarios?view=settings"
	const initial = `{"state":{"defaultContextExpression":""}}`
	const configured = `{"state":{"defaultContextExpression":"{{request.headers.X-Session-Id}}"}}`
	read := func(url, want string) {
		t.Helper()
		if raw := call("GET", url, reader, "", 200); strings.TrimSpace(raw) != want {
			t.Fatal(url, raw)
		}
	}
	read(path, initial)
	call("PUT", path, reader, configured, 403)
	call("PUT", path, owner, configured, 200)
	read(path, configured)
	read(local, configured)
	for _, bad := range []string{`{}`, `{"state":{"defaultContextExpression":null}}`, `{"state":{"defaultContextExpression":"{{bad}}"}}`, `{"state":{"defaultContextExpression":"a","defaultContextExpression":"b"}}`, configured + initial} {
		call("PUT", path, owner, bad, 400)
	}
	call("PUT", path+"?extra=1", owner, initial, 400)
	call("PUT", path, owner, strings.Repeat(" ", 65537), 413)
	call("POST", base+"/scenarios/reset", owner, "", 200)
	read(path, configured)
	call("PUT", local, owner, initial, 200)
	read(path, initial)
}

func checkWireDelay(t *testing.T, call mappingCall, owner, reader, base, id string) {
	t.Helper()
	path := base + "/settings/delayDistribution"
	local := "/api/v1/projects/" + id + "/delay-distribution"
	const none = `{"delayDistribution":{"type":"none"}}`
	call("PUT", path, reader, none, 403)
	for _, body := range []string{`{"delayDistribution":{"milliseconds":5,"type":"fixed"}}`, `{"delayDistribution":{"type":"uniform","lower":2,"upper":7}}`, `{"delayDistribution":{"type":"lognormal","median":5,"sigma":0.4,"maxValue":20}}`} {
		if got := call("PUT", path, owner, body, 200); strings.TrimSpace(got) != body {
			t.Fatal(got)
		}
		for _, bad := range []string{`{"delayDistribution":null}`, `{"delayDistribution":{"type":"uniform","lower":8,"upper":2}}`, `{"delayDistribution":{"type":"none","type":"fixed","milliseconds":0}}`} {
			call("PUT", path, owner, bad, 400)
		}
		for _, url := range []string{path, local} {
			if got := call("GET", url, reader, "", 200); strings.TrimSpace(got) != body {
				t.Fatal(url, got)
			}
		}
	}
	call("PUT", local, owner, none, 200)
	if got := call("GET", path, reader, "", 200); strings.TrimSpace(got) != none {
		t.Fatal(got)
	}
}

func checkWireChaos(t *testing.T, call mappingCall, owner, reader, base, public, id string) {
	t.Helper()
	path := base + "/settings/chaos"
	local := "/api/v1/projects/" + id + "/chaos"
	initial := call("GET", local, owner, "", 200)
	defer call("PUT", local, owner, initial, 200)
	const all = `{"chaos":{"enabled":false,"percentageFailures":13.5,"socketClose":{"enabled":true},"socketReset":{"enabled":true},"invalidHttp":{"enabled":true},"longDelay":{"enabled":true,"durationMillis":555},"httpErrors":[{"status":503}]}}`
	call("PUT", path, reader, all, 403)
	if got := call("PUT", path, owner, all, 200); strings.TrimSpace(got) != all {
		t.Fatal(got)
	}
	if got := call("GET", local, reader, "", 200); !strings.Contains(got, `"modes":["socket_close","socket_reset","invalid_http","long_delay","http_error"]`) {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"chaos":null}`, `{"chaos":{"percentageFailures":101}}`, `{"chaos":{"enabled":true}}`, `{"chaos":{"longDelay":{"enabled":true,"durationMillis":0}}}`, `{"chaos":{"httpErrors":[{"status":200}]}}`, `{"chaos":{"httpErrors":[{"status":500},{"status":500}]}}`, `{"chaos":{"socketClose":{"enable":true}}}`} {
		call("PUT", path, owner, bad, 400)
	}
	if got := call("GET", path, reader, "", 200); strings.TrimSpace(got) != all {
		t.Fatal(got)
	}
	call("PUT", path, owner, `{"chaos":{"enabled":true,"percentageFailures":100,"httpErrors":[{"status":503}]}}`, 200)
	call("GET", public+"/__chaos", "", "", 503)
	call("PUT", local, owner, `{"enabled":false,"modes":["socket_reset"],"statuses":[500]}`, 200)
	got := call("GET", path, reader, "", 200)
	if !strings.Contains(got, `"httpErrors":[]`) {
		t.Fatal(got)
	}
	call("PUT", path, owner, got, 200)
	if got := call("GET", local, reader, "", 200); !strings.Contains(got, `"modes":["socket_reset"]`) {
		t.Fatal(got)
	}
	call("GET", public+"/__chaos", "", "", 404)
}

func checkWireLimits(t *testing.T, call mappingCall, owner, reader, base, public, id string) {
	t.Helper()
	path := base + "/settings/rateLimits"
	local := "/api/v1/projects/" + id + "/rate-limits"
	const config = `{"rateLimits":{"main":{"rate":1,"unit":"minutes"},"other":{"rate":10,"unit":"seconds","burst":5}}}`
	const empty = `{"rateLimits":{}}`
	call("PUT", path, reader, config, 403)
	if got := call("PUT", path, owner, config, 200); strings.TrimSpace(got) != config {
		t.Fatal(got)
	}
	for _, bad := range []string{`{"rateLimits":null}`, `{"rateLimits":{"main":{"rate":0,"unit":"minutes"}}}`, `{"rateLimits":{"main":{"rate":1,"unit":"minutes"},"main":{"rate":3,"unit":"seconds"}}}`} {
		call("PUT", path, owner, bad, 400)
	}
	for _, url := range []string{path, local} {
		if got := call("GET", url, reader, "", 200); strings.TrimSpace(got) != config {
			t.Fatal(got)
		}
	}
	raw := call("POST", base+"/mappings", owner, `{"request":{"method":"GET","urlPath":"/limited"},"response":{"status":204,"transformers":["rate-limit"],"transformerParameters":{"rateLimitName":"main"}}}`, 201)
	var row testMapping
	if json.Unmarshal([]byte(raw), &row) != nil || row.ID == "" {
		t.Fatal(raw)
	}
	defer call("DELETE", base+"/mappings/"+row.ID, owner, "", 200)
	call("GET", public+"/limited", "", "", 204)
	call("GET", public+"/limited", "", "", 429)
	call("PUT", path, owner, config, 200)
	call("GET", public+"/limited", "", "", 429)
	call("PUT", path, owner, empty, 200)
	call("GET", public+"/limited", "", "", 204)
	if got := call("GET", local, reader, "", 200); strings.TrimSpace(got) != empty {
		t.Fatal(got)
	}
}

func checkWireNamedLimit(t *testing.T, call mappingCall, owner, reader, base, id string) {
	t.Helper()
	path := base + "/settings/rateLimits"
	item := path + "/one%20two"
	const create = `{"rateLimit":{"id":"one two","rate":1,"unit":"minutes"}}`
	call("POST", path, reader, create, 403)
	raw := call("POST", path, owner, create, 201)
	var link struct{ Links struct{ Self string } }
	if json.Unmarshal([]byte(raw), &link) != nil || link.Links.Self != item {
		t.Fatal(raw)
	}
	if got := call("GET", item, reader, "", 200); got != raw {
		t.Fatal(got)
	}
	call("POST", path, owner, create, 409)
	call("PUT", item, reader, create, 403)
	call("PUT", item, owner, `{"rateLimit":{"id":"other","rate":1,"unit":"days"}}`, 400)
	call("PUT", item+"?id=other", owner, create, 400)
	call("PUT", item, owner, `{"rateLimit":{"id":"one two","rate":3,"unit":"seconds"}}`, 200)
	if got := call("GET", "/api/v1/projects/"+id+"/rate-limits/one%20two", reader, "", 200); !strings.Contains(got, `"rate":3`) {
		t.Fatal(got)
	}
	call("DELETE", item, reader, "", 403)
	call("DELETE", item, owner, "{}", 400)
	call("DELETE", item, owner, "", 204)
	call("DELETE", item, owner, "", 404)
	call("GET", item, reader, "", 404)
	call("PUT", item, owner, create, 404)
	raw = call("POST", path, owner, `{"rateLimit":{"id":"a/b","rate":10,"unit":"seconds"}}`, 201)
	if json.Unmarshal([]byte(raw), &link) != nil || link.Links.Self != "/api/v1/projects/"+id+"/rate-limits?id=a%2Fb" {
		t.Fatal(raw)
	}
	call("GET", link.Links.Self, reader, "", 200)
	call("DELETE", link.Links.Self, owner, "", 204)
}

func checkWireContract(t *testing.T, call mappingCall, owner, reader, base, id string) {
	t.Helper()
	path := base + "/settings/openapi"
	local := "/api/v1/projects/" + id + "/openapi-contract"
	portal := "/api/v1/public/openapi/" + id
	const config = `{"openapi":{"portalEnabled":true,"portalSecurity":{"type":"NONE"},"validationMode":"hard_spec_compliant","generateOpenApiFromStubs":true,"generateStubsFromOpenApi":false,"generateDefaultStubs":true}}`
	if got := call("GET", path, reader, "", 200); !strings.Contains(got, `"validationMode":"none"`) {
		t.Fatal(got)
	}
	call("PUT", path, owner, config, 409)
	const document = `{"openapi":"3.0.3","info":{"title":"Store","version":"1"},"paths":{"/catalog":{"get":{"responses":{"200":{"description":"available"}}}}}}`
	call("PUT", local+"?scope=requests-and-responses", owner, document, 204)
	defer call("DELETE", local, owner, "", 204)
	call("PUT", path, reader, config, 403)
	call("PUT", path, owner, strings.Replace(config, "NONE", "UNKNOWN", 1), 422)
	call("GET", portal, "", "", 404)
	for _, bad := range []string{`{"openapi":null}`, `{"openapi":{"validationMode":"unknown"}}`, `{"openapi":{"generateDefaultStub":true}}`, `{"openapi":{"validationMode":null}}`} {
		call("PUT", path, owner, bad, 400)
	}
	if got := call("PUT", path, owner, config, 200); strings.TrimSpace(got) != config {
		t.Fatal(got)
	}
	if got := call("GET", path, reader, "", 200); strings.TrimSpace(got) != config {
		t.Fatal(got)
	}
	call("GET", portal, "", "", 200)
	if got := call("GET", local+"?view=settings", reader, "", 200); !strings.Contains(got, `"mode":"hard-spec"`) || !strings.Contains(got, `"validateResponses":true`) {
		t.Fatal(got)
	}
	call("PUT", path, owner, `{"openapi":{"generateDefaultStubs":true}}`, 200)
	call("GET", portal, "", "", 404)
	if got := call("GET", local+"?view=settings", reader, "", 200); !strings.Contains(got, `"mode":"none"`) || !strings.Contains(got, `"generateDefaults":true`) {
		t.Fatal(got)
	}
	if got := call("GET", local, reader, "", 200); got != document {
		t.Fatal(got)
	}
}

func checkWireDocument(t *testing.T, call mappingCall, owner, reader, base, public, id string) {
	t.Helper()
	path := base + "/open-api"
	local := "/api/v1/projects/" + id + "/openapi-contract"
	doc := `# preserve comments
openapi: 3.0.3
info: {title: Sample, version: '1'}
paths:
  /stock:
    get:
      responses:
        '200':
          description: available
          content:
            text/plain:
              example: tea
`
	encode := func(value string) string {
		raw, err := json.Marshal(map[string]any{"openApi": map[string]string{"doc": value}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	read := func(expected string) {
		t.Helper()
		got := call("GET", path, reader, "", 200)
		if strings.TrimSpace(got) != encode(expected) {
			t.Fatal(got)
		}
	}
	read("")
	call("PUT", path, reader, encode(doc), 403)
	call("PUT", path, owner, encode(doc), 204)
	defer call("DELETE", local, owner, "", 204)
	read(doc)
	generated := func() string {
		t.Helper()
		var rows struct{ Mappings []testMapping }
		if err := json.Unmarshal([]byte(call("GET", base+"/mappings", reader, "", 200)), &rows); err != nil {
			t.Fatal(err)
		}
		for _, m := range rows.Mappings {
			if m.Response.Body == "tea" || m.Response.Body == "coffee" {
				return m.ID
			}
		}
		t.Fatal("missing generated stock mapping")
		return ""
	}
	key := generated()
	defer call("DELETE", base+"/mappings/"+key, owner, "", 200)
	if got := call("GET", public+"/stock", "", "", 200); got != "tea" {
		t.Fatal(got)
	}
	for _, bad := range []string{`{}`, `{"openApi":{"doc":"x","doc":"y"}}`, encode("bad"), encode(""), `{"openApi":{"doc":true}}`, `{"openApi":{"unknown":"secret"}}`} {
		call("PUT", path, owner, bad, 400)
	}
	call("PUT", path, owner, encode(strings.Repeat("x", 2<<20+1)), 413)
	read(doc)
	call("PUT", local+"?mode=soft&publicDocumentation=true&portalSecurity=OIDC", owner, doc, 204)
	next := strings.NewReplacer("3.0.3", "3.1.1", "tea", "coffee").Replace(doc)
	call("PUT", path, owner, encode(next), 204)
	if got := call("GET", local, reader, "", 200); got != next {
		t.Fatal(got)
	}
	if got := call("GET", public+"/stock", "", "", 200); got != "coffee" {
		t.Fatal(got)
	}
	call("GET", "/api/v1/public/openapi/"+id, "", "", 401)
	call("PUT", path, owner, encode(`{"openapi":"3.0.3","info":{"title":"Blank","version":"1"},"paths":{}}`), 204)
	// Removing a path from a document must retain its previously generated stub.
	if got := call("GET", public+"/stock", "", "", 200); got != "coffee" || generated() != key {
		t.Fatal(got)
	}
}
