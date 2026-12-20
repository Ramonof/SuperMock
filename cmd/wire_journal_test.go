package app

import (
	"encoding/json"
	"github.com/google/uuid"
	"strings"
	"testing"
)

func checkWireJournal(t *testing.T, call mappingCall, owner, reader, id string) {
	t.Helper()
	root := "/api/v1/mock-apis/" + id + "/requests"
	alias := "/api/v1/projects/" + id + "/requests"
	public := "/projects/" + id
	call("GET", public+"/journal-one?hidden=1", "", "", 404)
	call("POST", public+"/journal-two", "", "private", 404)
	call("POST", root+"/count", "", "{}", 401)
	call("OPTIONS", root+"/count", reader, "", 204)
	for criteria, want := range map[string]string{
		`{"method":"GET","urlPath":"/journal-one"}`:                          `{"count":1}`,
		`{"method":"ANY","urlPathPattern":"/journal-.+"}`:                    `{"count":2}`,
		`{"method":"GET","urlPath":"/journal-two"}`:                          `{"count":0}`,
		`{"url":"/journal-one?hidden=1"}`:                                    `{"count":0}`,
		`{"urlPath":"/journal-two","bodyPatterns":[{"contains":"private"}]}`: `{"count":0}`,
	} {
		if got := call("POST", alias+"/count", reader, criteria, 200); strings.TrimSpace(got) != want {
			t.Fatalf("count %s = %s", criteria, got)
		}
	}
	for _, bad := range []string{"", "[]", "null", "{} {}", `{"method":"GET","method":"POST"}`, `{"headers":{"X":{"equalTo":"a","equalTo":"b"}}}`, `{"urlPathPattern":"["}`, `{"limit":1}`} {
		call("POST", root+"/count", owner, bad, 400)
	}
	call("POST", root+"/count?method=GET", reader, "{}", 400)
	call("POST", root+"/count", reader, strings.Repeat(" ", 1<<20)+"{}", 413)
	checkJournalList(t, call, root, alias, reader)
	rawFind := call("POST", alias+"/find", reader, `{"urlPathPattern":"/journal-.+"}`, 200)
	var found struct {
		Requests []struct {
			ID, URL, Method string
			LoggedDate      int64
		}
	}
	if json.Unmarshal([]byte(rawFind), &found) != nil || len(found.Requests) != 2 || found.Requests[0].URL != "/journal-two" || found.Requests[0].LoggedDate == 0 || found.Requests[1].Method != "GET" || strings.Contains(rawFind, "private") || strings.Contains(rawFind, "hidden=1") {
		t.Fatal(rawFind)
	}
	call("GET", root+"/"+found.Requests[0].ID, reader, "", 200)
	call("POST", root+"/find", reader, `{"unknown":1}`, 400)
	if empty := call("POST", root+"/find", owner, `{"urlPath":"/journal-empty"}`, 200); strings.TrimSpace(empty) != `{"requests":[]}` {
		t.Fatal(empty)
	}
	call("GET", public+"/journal-delete", "", "", 404)
	var latest journalPage
	raw := call("GET", root+"?limit=1", reader, "", 200)
	if json.Unmarshal([]byte(raw), &latest) != nil || len(latest.Requests) != 1 || latest.Requests[0].Request.URL != "/journal-delete" {
		t.Fatal(raw)
	}
	key := "/" + latest.Requests[0].ID
	call("DELETE", root+key, reader, "", 403)
	call("DELETE", root+key+"?other=1", owner, "", 400)
	call("DELETE", root+key, owner, "{}", 400)
	call("GET", alias+key, reader, "", 200)
	call("DELETE", alias+key, owner, "", 200)
	call("DELETE", root+key, owner, "", 404)
	call("GET", root+key, reader, "", 404)
	checkJournalRemoval(t, call, root, alias, owner, reader)
	checkJournalUnmatched(t, call, root, alias, public, owner, reader)
	call("DELETE", root, reader, "", 403)
	call("DELETE", root+"?since=2020-01-01", owner, "", 400)
	call("DELETE", root, owner, `{"method":"GET"}`, 400)
	if left := call("GET", root, reader, "", 200); !strings.Contains(left, "/real-miss") {
		t.Fatal(left)
	}
	call("DELETE", alias, owner, "", 200)
	call("DELETE", root, owner, "", 200)
	if left := call("POST", root+"/count", reader, "{}", 200); strings.TrimSpace(left) != `{"count":0}` {
		t.Fatal(left)
	}
	call("GET", public+"/before-reset", "", "", 404)
	call("POST", root+"/reset", reader, "", 403)
	call("OPTIONS", root+"/reset", reader, "", 204)
	call("POST", alias+"/reset?method=GET", owner, "", 400)
	call("POST", alias+"/reset", owner, "{}", 400)
	if before := call("GET", root, reader, "", 200); !strings.Contains(before, "/before-reset") {
		t.Fatal(before)
	}
	call("POST", root+"/reset", owner, "", 200)
	if after := call("POST", alias+"/find", reader, "{}", 200); strings.TrimSpace(after) != `{"requests":[]}` {
		t.Fatal(after)
	}
}

type journalPage struct {
	Requests []struct {
		ID      string
		Request struct {
			URL, Method, LoggedDateString string
			LoggedDate                    int64
		}
		ResponseDefinition struct {
			Status             int
			FromConfiguredStub bool
		}
	}
	Meta                   struct{ Total int }
	RequestJournalDisabled *bool
}

func checkJournalList(t *testing.T, call mappingCall, root, alias, reader string) {
	t.Helper()
	read := func(path string) journalPage {
		t.Helper()
		var page journalPage
		raw := call("GET", path, reader, "", 200)
		if json.Unmarshal([]byte(raw), &page) != nil || page.Requests == nil || page.RequestJournalDisabled == nil || *page.RequestJournalDisabled || strings.Contains(raw, "hidden=1") || strings.Contains(raw, "private") {
			t.Fatal(raw)
		}
		return page
	}
	page := read(root + "?limit=1")
	if len(page.Requests) != 1 || page.Meta.Total < 2 {
		t.Fatal(page)
	}
	row := page.Requests[0]
	if uuid.Validate(row.ID) != nil || row.Request.URL != "/journal-two" || row.Request.Method != "POST" || row.Request.LoggedDate == 0 || row.ResponseDefinition.Status != 404 || row.ResponseDefinition.FromConfiguredStub {
		t.Fatal(row)
	}
	detail := call("GET", alias+"/"+row.ID, reader, "", 200)
	var event struct {
		ID                 string
		Request            struct{ URL string }
		ResponseDefinition struct{ Status int }
	}
	if json.Unmarshal([]byte(detail), &event) != nil || event.ID != row.ID || event.Request.URL != row.Request.URL || event.ResponseDefinition.Status != 404 || strings.Contains(detail, "private") {
		t.Fatal(detail)
	}
	call("GET", root+"/1", reader, "", 400)
	call("GET", root+"/"+uuid.NewString(), reader, "", 404)
	call("GET", root+"/"+row.ID, "", "", 401)
	if all := read(alias); all.Meta.Total != len(all.Requests) || all.Requests[0].ID != row.ID {
		t.Fatal(all)
	}
	if later := read(root + "?since=" + row.Request.LoggedDateString); later.Meta.Total != 0 || len(later.Requests) != 0 {
		t.Fatal(later)
	}
	for _, bad := range []string{"limit=0", "limit=1&limit=2", "since=yesterday", "other=1", "limit=%zz"} {
		call("GET", root+"?"+bad, reader, "", 400)
	}
}

func checkJournalUnmatched(t *testing.T, call mappingCall, root, alias, public, owner, reader string) {
	t.Helper()
	mappings := strings.TrimSuffix(root, "/requests") + "/mappings"
	raw := call("POST", mappings, owner, `{"request":{"method":"GET","urlPath":"/configured-404"},"response":{"status":404,"body":"expected"}}`, 201)
	var mapping testMapping
	if json.Unmarshal([]byte(raw), &mapping) != nil || mapping.ID == "" {
		t.Fatal(raw)
	}
	if body := call("GET", public+"/configured-404", "", "", 404); body != "expected" {
		t.Fatal(body)
	}
	call("DELETE", mappings+"/"+mapping.ID, owner, "", 200)
	call("GET", public+"/real-miss", "", "", 404)
	call("GET", root+"/unmatched", "", "", 401)
	call("GET", root+"/unmatched?status=404", owner, "", 400)
	for _, base := range []string{root, alias} {
		var result struct{ Requests []struct{ ID, URL string } }
		raw = call("GET", base+"/unmatched", reader, "", 200)
		if json.Unmarshal([]byte(raw), &result) != nil || len(result.Requests) == 0 || result.Requests[0].URL != "/real-miss" || uuid.Validate(result.Requests[0].ID) != nil || strings.Contains(raw, "configured-404") {
			t.Fatal(raw)
		}
	}
}

func checkJournalRemoval(t *testing.T, call mappingCall, root, alias, owner, reader string) {
	t.Helper()
	const filter = `{"method":"GET","urlPathPattern":"/journal-.+"}`
	call("POST", root+"/remove", reader, filter, 403)
	const optional = `"customMatcher":{"name":"data-exists","parameters":{"id":"catalog","matcherEnabled":false}}`
	call("POST", root+"/remove", owner, "{"+optional+"}", 400)
	if got := call("POST", root+"/count", reader, `{"urlPath":"/journal-two",`+optional+"}", 200); strings.TrimSpace(got) != `{"count":1}` {
		t.Fatal(got)
	}
	for _, bad := range []string{"", "{}", `{"method":"ANY"}`, `{"method":"POST","method":"GET"}`, `{"headers":{"X":{"equalTo":"a","equalTo":"b"}}}`, `{"urls":"/journal-one"}`} {
		call("POST", root+"/remove", owner, bad, 400)
	}
	before := call("POST", root+"/find", reader, filter, 200)
	removed := call("POST", alias+"/remove", owner, filter, 200)
	if before != removed || !strings.Contains(removed, "/journal-one") {
		t.Fatal(before, removed)
	}
	if after := call("POST", root+"/remove", owner, filter, 200); strings.TrimSpace(after) != `{"requests":[]}` {
		t.Fatal(after)
	}
	if rest := call("POST", root+"/count", reader, `{"urlPath":"/journal-two"}`, 200); strings.TrimSpace(rest) != `{"count":1}` {
		t.Fatal(rest)
	}
}
