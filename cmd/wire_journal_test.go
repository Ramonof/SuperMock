package app

import (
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
}
