package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPlaybackSpecErrors(t *testing.T)         { checkRunnerSpecErrors(t, false) }
func TestRunnerExtensionsSpecErrors(t *testing.T) { checkRunnerSpecErrors(t, true) }

func checkRunnerSpecErrors(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {port: -1, open_api: {validation_mode: hard-spec}}
  other: {port: -1}
`)
	writePlayback(t, dir, "shop/stub-mappings.yaml", runnerContractMappings)
	writePlayback(t, dir, "other/stub-mappings.yaml", "mappings: []")
	doc := strings.Replace(runnerContract, "  /price:", `        '422':
          description: Invalid order
          content:
            text/plain:
              example: '{{request.method}} {{request.path}} {{response.status}} {{message}}'
            application/problem+json:
              example: {sku: '{{jsonPath request.body "$.sku"}}', details: '{{errors}}'}
  /price:`, 1) + `        '5XX':
          description: Invalid quote
          content:
            text/plain:
              example: 'failed {{response.status}} on {{request.path}}'
`
	writePlayback(t, dir, "shop/openapi.yaml", doc)
	var shop string
	if java {
		_, routes := startExtensionFixture(t, dir)
		shop = routes["Serving shop"]
	} else {
		shop = startPlayback(t, 2, "--wiremock-dir", dir)["shop"]
	}
	call := func(method, path, accept string, want int, media string) string {
		t.Helper()
		var body io.Reader
		if method == "POST" {
			body = strings.NewReader(`{"sku":"A<B"}`)
		}
		req, err := http.NewRequest(method, shop+path, body)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		if accept != "" {
			req.Header.Set("Accept", accept)
		}
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want || res.Header.Get("Content-Type") != media || res.Header.Get("X-Result") != "" {
			t.Fatalf("%s %d %v %s %v", path, res.StatusCode, res.Header, data, err)
		}
		return string(data)
	}
	if got := call("POST", "/buy", "", 422, "text/plain"); got != "POST /buy 422 Request failed OpenAPI validation" {
		t.Fatal(got)
	}
	got := call("POST", "/buy", "text/plain;q=0.1, application/problem+json", 422, "application/problem+json")
	var result struct {
		SKU     string
		Details []string
	}
	if err := json.Unmarshal([]byte(got), &result); err != nil || result.SKU != "A<B" || len(result.Details) == 0 {
		t.Fatal(got, err)
	}
	if got := call("POST", "/buy", "image/png", 422, "application/json"); !strings.Contains(got, `"code":103`) {
		t.Fatal(got)
	}
	if got := call("GET", "/price", "", 500, "text/plain"); got != "failed 500 on /price" {
		t.Fatal(got)
	}
	if got := call("GET", "/unknown", "", 400, "application/json"); !strings.Contains(got, `"code":103`) {
		t.Fatal(got)
	}
}
