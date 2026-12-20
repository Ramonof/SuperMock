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
