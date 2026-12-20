package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRunnerExtensionsRateLimits(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(204)
	}))
	defer upstream.Close()
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	bundle := localLimitRules + `  - request: {method: POST, urlPath: /submit}
    scenarioName: Order
    requiredScenarioState: Started
    newScenarioState: Paid
    response: {proxyBaseUrl: '` + upstream.URL + `'}
  - request: {method: GET, urlPath: /stage}
    scenarioName: Order
    requiredScenarioState: Started
    response: {body: open, transformers: [rate-limit], transformerParameters: {rateLimitName: health}}
  - request: {method: GET, urlPath: /stage}
    scenarioName: Order
    requiredScenarioState: Paid
    priority: 1
    response: {body: paid}
`
	for _, key := range []string{"shop", "other"} {
		writePlayback(t, dir, key+"/stub-mappings.yaml", bundle)
		writePlayback(t, dir, key+"/rate-limits.yaml", localLimits)
	}
	_, routes := startExtensionFixture(t, dir, "--allow-proxy-origin", upstream.URL)
	shop, other := routes["Serving shop"], routes["Serving other"]
	playbackRequest(t, "POST", shop+"/orders", "wrong", 404)
	playbackRequest(t, "POST", shop+"/orders", "valid", 201)
	playbackRequest(t, "GET", shop+"/from-loader", "", 200)
	resp, err := http.Post(shop+"/submit", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" || calls.Load() != 0 {
		t.Fatal(resp.StatusCode, resp.Header, calls.Load())
	}
	if got := playbackRequest(t, "GET", shop+"/stage", "", 200); got != "open" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", shop+"/ping", "", 429)
	playbackRequest(t, "POST", other+"/submit", "", 204)
	if got := playbackRequest(t, "GET", other+"/stage", "", 200); got != "paid" || calls.Load() != 1 {
		t.Fatal(got, calls.Load())
	}
	reload := func(want int) {
		t.Helper()
		playbackRequest(t, "POST", routes["Serving Runner admin"]+"/v1/serve/reload", "", want)
	}
	writePlayback(t, dir, "shop/rate-limits.yaml", "rateLimits: {}")
	reload(500)
	playbackRequest(t, "GET", shop+"/read", "", 429)
	writePlayback(t, dir, "shop/rate-limits.yaml", strings.Replace(localLimits, "burst: 1", "burst: 2", 1))
	reload(200)
	playbackRequest(t, "GET", shop+"/read", "", 200)
	playbackRequest(t, "GET", shop+"/ping", "", 429)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "ready", "changed", 1))
	reload(200)
	playbackRequest(t, "GET", shop+"/ping", "", 429)
	if got := playbackRequest(t, "GET", shop+"/read", "", 200); got != "changed" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", shop+"/read", "", 200)
	playbackRequest(t, "GET", shop+"/read", "", 429)
}
