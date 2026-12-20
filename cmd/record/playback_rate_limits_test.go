package main

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

const localLimitRules = `mappings:
  - request: {method: POST, urlPath: /orders, bodyPatterns: [{equalTo: valid}]}
    response: {status: 201, transformers: [rate-limit], transformerParameters: {rateLimitName: sales}}
  - request: {method: GET, urlPath: /read}
    response: {body: ready}
  - request: {method: GET, urlPath: /ping}
    response: {body: ping, transformers: [rate-limit], transformerParameters: {rateLimitName: health}}
`
const localLimits = `rateLimits:
  sales: {rate: 1, unit: hours, burst: 1}
  health: {rate: 1, unit: days}
default: sales
`

func TestPlaybackRateLimitReload(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	for _, key := range []string{"shop", "other"} {
		writePlayback(t, dir, key+"/stub-mappings.yaml", localLimitRules)
		writePlayback(t, dir, key+"/rate-limits.yaml", localLimits)
	}
	routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	base := routes["shop"]
	reload := func(code int) {
		t.Helper()
		playbackRequest(t, "POST", routes["Runner admin"]+"/v1/serve/reload", "", code)
	}
	playbackRequest(t, "POST", base+"/orders", "invalid", 404)
	playbackRequest(t, "POST", base+"/orders", "valid", 201)
	playbackRequest(t, "GET", base+"/read", "", 200)
	playbackRequest(t, "GET", base+"/read", "", 429)
	playbackRequest(t, "GET", base+"/ping", "", 200)
	playbackRequest(t, "GET", routes["other"]+"/read", "", 200)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(localLimitRules, "ready", "changed", 1))
	reload(200)
	playbackRequest(t, "GET", base+"/read", "", 429)
	for _, invalid := range []string{
		"rateLimits: {}", "default: missing\nrateLimits: {}", "rateLimits: {sales: {rate: 0, unit: days}}",
		"rateLimits: {a: {rate: 1, unit: days, burst: -1}}", localLimits + "bad: true\n", localLimits + "---\n{}",
		strings.Replace(localLimits, "rate: 1", "rate: 1.5", 1),
	} {
		writePlayback(t, dir, "shop/rate-limits.yaml", invalid)
		reload(500)
		playbackRequest(t, "GET", base+"/read", "", 429)
	}
	writePlayback(t, dir, "shop/rate-limits.yaml", strings.Replace(localLimits, "burst: 1", "burst: 2", 1))
	reload(200)
	if body := playbackRequest(t, "GET", base+"/read", "", 200); body != "changed" {
		t.Fatal(body)
	}
	playbackRequest(t, "GET", base+"/ping", "", 429)
}

func TestPlaybackRateLimitDocument(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n")
	writePlayback(t, dir, "shop/stub-mappings.yaml", "mappings: []")
	cfg, err := parsePlayback([]string{"--wiremock-dir", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{`{"rateLimits":{"a":{"unit":"days","rate":1}},"default":"a"}`, "rateLimits: {}\n", localLimits} {
		writePlayback(t, dir, "shop/rate-limits.yaml", doc)
		if _, err := preparePlayback(cfg, io.Discard); err != nil {
			t.Fatal(doc, err)
		}
	}
	for i, doc := range []string{"", "null", "rateLimits: null", "rateLimits: {a: {rate: 1, unit: unknown}}", "rateLimits: {a: {rate: 2, unit: hours, foo: 2}}", localLimits + "default: sales\n", "rateLimits: {a: {rate: 1, unit: days, burst: null}}", fmt.Sprintf("rateLimits: {}\n#%s", strings.Repeat("a", 1<<20))} {
		writePlayback(t, dir, "shop/rate-limits.yaml", doc)
		if _, err := preparePlayback(cfg, io.Discard); err == nil {
			t.Error("invalid rate-limits.yaml accepted", i)
		}
	}
}
