package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRunnerJournalFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--max-request-journal-entries", "1"},
		{"--wiremock-jar", "core.jar", "--max-request-journal-entries", "-1"},
		{"--wiremock-jar", "core.jar", "--max-request-journal-entries", "1001"},
	} {
		if _, err := playbackFlags(args, io.Discard, true); err == nil {
			t.Fatal(args)
		}
	}
	if _, err := playbackFlags([]string{"--max-request-journal-entries", "1"}, io.Discard, false); err == nil {
		t.Fatal("run has no Java extensions")
	}
	cfg, err := playbackFlags([]string{"--wiremock-jar", "core.jar", "--max-request-journal-entries", "1000"}, io.Discard, true)
	if err != nil || cfg.journalEntries != 1000 {
		t.Fatal(cfg, err)
	}
}

type fixtureHistory struct {
	Count    int
	Disabled bool
	Stored   int
	Rows     []struct {
		URL, Body, Prefix string
		Matched           bool
		Status            int
	}
}

func readFixtureHistory(t *testing.T, base string, expected int) fixtureHistory {
	t.Helper()
	raw := playbackRequest(t, "GET", base+"/__admin/fixture-journal", "", 200)
	var got fixtureHistory
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got.Stored != expected || got.Count != expected || len(got.Rows) != expected {
		t.Fatal(raw, err)
	}
	return got
}

func TestRunnerExtensionsJournal(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const bundle = `mappings:
  - request: {method: GET, url: /slow}
    response: {body: slow, chunkedDribbleDelay: {numberOfChunks: 2, totalDuration: 1000}}
  - request: {method: GET, url: /item}
    response: {status: 201, body: saved, transformers: [fixture-transform]}
  - request: {method: GET, url: /ok}
    response: {body: ok}
`
	for _, service := range []string{"shop", "other"} {
		writePlayback(t, dir, service+"/stub-mappings.yaml", bundle)
	}
	_, routes := startExtensionFixture(t, dir, "--max-request-journal-entries", "2")
	base, other := routes["Serving shop"], routes["Serving other"]
	if readFixtureHistory(t, base, 0).Disabled {
		t.Fatal("journal was disabled")
	}
	playbackRequest(t, "GET", base+"/__admin/requests", "", 404)
	playbackRequest(t, "GET", base+"/ok", "", 200)
	playbackRequest(t, "GET", base+"/missing", "", 404)
	playbackRequest(t, "GET", base+"/item", "", 201)
	got := readFixtureHistory(t, base, 2)
	first, last := got.Rows[0], got.Rows[1]
	if first.URL != "/item" || first.Status != 201 || first.Body != "changed:saved" || !first.Matched || last.URL != "/missing" || last.Matched || last.Status != 404 {
		t.Fatal(got)
	}
	readFixtureHistory(t, other, 0)
	reload := routes["Serving Runner admin"] + "/v1/serve/reload"
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "  - request:", "  - name: reject-after-create\n    request:", 1))
	playbackRequest(t, "POST", reload, "", 500)
	if readFixtureHistory(t, base, 2).Rows[0] != first {
		t.Fatal("lost journal on failed reload")
	}
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "body: saved", "body: new", 1))
	playbackRequest(t, "POST", reload, "", 200)
	readFixtureHistory(t, base, 0)
	slow, err := http.Get(base + "/slow")
	if err != nil {
		t.Fatal(err)
	}
	defer slow.Body.Close()
	readFixtureHistory(t, base, 1)
	playbackRequest(t, "DELETE", base+"/__admin/fixture-journal", "", 200)
	if b, err := io.ReadAll(slow.Body); err != nil || string(b) != "slow" {
		t.Fatal(string(b), err)
	}
	readFixtureHistory(t, base, 0)
	playbackRequest(t, "GET", base+"/item", "", 201)
	if readFixtureHistory(t, base, 1).Rows[0].Body != "changed:new" {
		t.Fatal("stale response")
	}
}

func TestRunnerJournalLimitFlags(t *testing.T) {
	const limit = "--logged-response-body-size-limit"
	for _, args := range [][]string{{limit, "12"}, {"--wiremock-jar", "x", limit, "-1"}, {"--wiremock-jar", "x", limit, "2147483648"}, {"--wiremock-jar", "x", limit, "1kb"}} {
		if _, err := playbackFlags(args, io.Discard, true); err == nil {
			t.Fatal(args)
		}
	}
	cfg, err := playbackFlags([]string{"--wiremock-jar", "x", limit, "0"}, io.Discard, true)
	if err != nil || cfg.loggedResponseLimit == nil || *cfg.loggedResponseLimit != 0 || cfg.journalEntries != 0 {
		t.Fatal(cfg, err)
	}
}

func TestRunnerExtensionsJournalBodyLimit(t *testing.T) {
	for _, limit := range []string{"0", "3"} {
		t.Run(limit, func(t *testing.T) {
			dir := t.TempDir()
			writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
			writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
			writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: GET, url: /item}
    response: {status: 201, body: hello, transformers: [fixture-transform]}
  - request: {method: GET, url: /binary}
    response: {status: 200, base64Body: AP9BAgM=}
`)
			_, routes := startExtensionFixture(t, dir, "--max-request-journal-entries", "2", "--logged-response-body-size-limit", limit)
			base := routes["Serving shop"]
			if got := playbackRequest(t, "GET", base+"/item", "", 201); got != "changed:hello" {
				t.Fatal(got)
			}
			if got := playbackRequest(t, "GET", base+"/binary", "", 200); got != "\x00\xffA\x02\x03" {
				t.Fatal(got)
			}
			rows := readFixtureHistory(t, base, 2).Rows
			text, binary := "cha", "AP9B"
			if limit == "0" {
				text, binary = "", ""
			}
			if rows[0].Prefix != binary || rows[1].Body != text || rows[1].Status != 201 {
				t.Fatal(rows)
			}
		})
	}
}

func TestRunnerExtensionsJournalBudget(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: POST, urlPath: /upload}
    response: {status: 202, body: ok}
`)
	_, routes := startExtensionFixture(t, dir, "--max-request-journal-entries", "10")
	base := routes["Serving shop"]
	// The two bodies exceed the byte budget together, well before the count cap.
	body := strings.Repeat("A", 9<<20)
	for _, path := range []string{"/upload?first", "/upload?second"} {
		if got := playbackRequest(t, "POST", base+path, body, 202); got != "ok" {
			t.Fatal(got)
		}
		if last := readFixtureHistory(t, base, 1).Rows[0]; last.URL != path || last.Body != "ok" {
			t.Fatal(last)
		}
	}
	playbackRequest(t, "POST", base+"/upload?small", "ok", 202)
	readFixtureHistory(t, base, 2)
	playbackRequest(t, "DELETE", base+"/__admin/fixture-latest", "", 200)
	if last := readFixtureHistory(t, base, 1).Rows[0]; last.URL != "/upload?second" {
		t.Fatal(last)
	}
	playbackRequest(t, "DELETE", base+"/__admin/fixture-latest", "", 200)
	readFixtureHistory(t, base, 0)
}
