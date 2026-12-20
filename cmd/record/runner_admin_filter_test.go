package main

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"
)

func TestRunnerExtensionsAdminFilter(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request:
      method: GET
      url: /echo
      headers: {X-Admin-Filtered: {absent: true}}
    response: {body: stub}
`)
	ctx, routes := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$AdminFilter", "fixture.Fixture$AdminEcho"})
	base := routes["Serving shop"]
	checkEcho := func() {
		t.Helper()
		var result struct{ Filtered bool }
		body := playbackRequest(t, "GET", base+"/__admin/echo", "", 200)
		if err := json.Unmarshal([]byte(body), &result); err != nil || !result.Filtered {
			t.Fatal("admin handler did not receive the filtered request", body, err)
		}
	}
	checkEcho()
	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/__admin/echo", http.StatusNoContent, ""},
		{"/echo", http.StatusOK, "stub"},
	} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+tc.path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Fixture-Mode", "stop")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != tc.status || string(body) != tc.body {
			t.Fatal(tc.path, resp.StatusCode, string(body), err)
		}
	}
	playbackRequest(t, "GET", base+"/echo", "", 200)
	playbackRequest(t, "GET", base+"/__admin/mappings", "", 404)
	playbackRequest(t, "POST", routes["Serving Runner admin"]+"/v1/serve/reload", "", 200)
	checkEcho()
}
