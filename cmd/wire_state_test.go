package app

import (
	"encoding/json"
	"strings"
	"testing"
)

func checkWireState(t *testing.T, call mappingCall, owner, reader, id string) {
	t.Helper()
	mappings := "/api/v1/mock-apis/" + id + "/mappings"
	public := "/projects/" + id + "/state/"
	var ids []string
	create := func(body, field string) {
		t.Helper()
		raw := call("POST", mappings, owner, body, 201)
		var saved testMapping
		if json.Unmarshal([]byte(raw), &saved) != nil || saved.ID == "" {
			t.Fatal(raw)
		}
		ids = append(ids, saved.ID)
		if got := call("GET", mappings+"/"+saved.ID, reader, "", 200); !strings.Contains(got, field) || strings.Contains(got, "supermockState") {
			t.Fatal(got)
		}
	}
	const set = `{"request":{"method":"POST","urlPathTemplate":"/state/{session}"},"response":{"transformers":["response-template"],"body":"{{local}}"},"serveEventListeners":[{"name":"change-state","parameters":{"operations":[
 {"operation":"REQUEST_VAR","key":"local","value":"{{request.body}}!"},
 {"operation":"SET","context":"{{request.path.session}}","key":"item","value":"{{local}}"},
 {"operation":"SET","context":"{{request.path.session}}","key":"status","value":"ready"}
 ]}}]}`
	call("POST", mappings, reader, set, 403)
	create(set, "REQUEST_VAR")
	create(`{"request":{"method":"GET","urlPathTemplate":"/state/{session}","customMatcher":{"name":"require-state","parameters":{"requirements":[{"context":"{{request.path.session}}","key":"status","equalTo":"ready"},{"context":"{{request.path.session}}","key":"local","absent":true}]}}},"response":{"body":"{{state 'item' context=request.path.session}}","transformers":["response-template"]}}`, "require-state")
	create(`{"request":{"method":"DELETE","urlPathTemplate":"/state/{session}"},"response":{"status":204},"serveEventListeners":[{"name":"change-state","parameters":{"operations":[{"operation":"DELETE","context":"{{request.path.session}}","key":"status"}]}}]}`, "change-state")
	create(`{"request":{"method":"PUT","urlPathTemplate":"/state/{session}"},"response":{"status":204},"serveEventListeners":[{"name":"change-state","parameters":{"operations":[{"operation":"DELETE_CONTEXT","context":"{{request.path.session}}"}]}}]}`, "DELETE_CONTEXT")
	call("GET", public+"A", "", "", 404)
	for _, session := range []string{"A", "B"} {
		if body := call("POST", public+session, "", session, 200); body != session+"!" {
			t.Fatal(body)
		}
		if body := call("GET", public+session, "", "", 200); body != session+"!" {
			t.Fatal(body)
		}
	}
	journal := "/api/v1/mock-apis/" + id + "/requests"
	const criteria = `{"urlPathTemplate":"/state/{session}","method":"POST","customMatcher":{"name":"require-state","parameters":{"requirements":[{"key":"status","context":"{{request.path.session}}","equalTo":"ready"}]}}}`
	count := func(want string) {
		t.Helper()
		if got := call("POST", journal+"/count", reader, criteria, 200); strings.TrimSpace(got) != want {
			t.Fatal(got)
		}
	}
	count(`{"count":2}`)
	call("DELETE", public+"A", "", "", 204)
	count(`{"count":1}`)
	found := call("POST", journal+"/find", reader, criteria, 200)
	if !strings.Contains(found, "/state/B") || strings.Contains(found, "/state/A") {
		t.Fatal(found)
	}
	call("POST", journal+"/remove", reader, criteria, 403)
	call("POST", journal+"/remove", owner, strings.ReplaceAll(criteria, "status", "{{request.body}}"), 400)
	count(`{"count":1}`)
	if removed := call("POST", journal+"/remove", owner, criteria, 200); removed != found {
		t.Fatal(removed)
	}
	count(`{"count":0}`)
	if got := call("POST", journal+"/find", reader, `{"method":"POST","urlPath":"/state/A"}`, 200); !strings.Contains(got, "/state/A") {
		t.Fatal(got)
	}
	call("GET", public+"A", "", "", 404)
	if body := call("GET", public+"B", "", "", 200); body != "B!" {
		t.Fatal(body)
	}
	call("PUT", public+"B", "", "", 204)
	call("GET", public+"B", "", "", 404)
	call("PUT", public+"A", "", "", 204)
	for _, key := range ids {
		call("DELETE", mappings+"/"+key, owner, "", 200)
	}
}
