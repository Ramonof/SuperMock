package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const runnerContract = `openapi: 3.0.3
info: {title: Shop, version: "1"}
paths:
  /buy:
    post:
      parameters:
        - {in: query, name: qty, required: true, schema: {type: integer, minimum: 1}}
      requestBody:
        required: true
        content:
          application/json:
            schema: {type: object, required: [sku], properties: {sku: {type: string}}}
      responses:
        "201":
          description: Bought
          content:
            application/json:
              schema: {type: object, required: [sku], properties: {sku: {type: string}}}
  /price:
    get:
      responses:
        "200":
          description: Price
          content:
            application/json:
              schema: {type: number}
`

const runnerContractMappings = `mappings:
  - scenarioName: Sale
    requiredScenarioState: Started
    newScenarioState: Sold
    request: {method: POST, urlPath: /buy}
    response:
      status: 201
      headers: {Content-Type: application/json, X-Result: mock}
      body: '{{{request.body}}}'
      transformers: [response-template]
  - request: {method: GET, urlPath: /price}
    response:
      headers: {Content-Type: application/json, X-Result: mock}
      body: '"five"'
`

func TestPlaybackOpenAPI(t *testing.T)         { checkRunnerContract(t, false) }
func TestRunnerExtensionsOpenAPI(t *testing.T) { checkRunnerContract(t, true) }

func checkRunnerContract(t *testing.T, java bool) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", `services:
  shop: {port: -1, open_api: {validation_mode: soft}}
  other: {port: -1}
`)
	writePlayback(t, dir, "wiremock-ci.yaml", `services:
  shop: {open_api: {validation_mode: hard}}
  other: {}
`)
	for _, name := range []string{"shop", "other"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", runnerContractMappings)
	}
	writePlayback(t, dir, "shop/openapi.yaml", runnerContract)
	var shop, other, admin string
	if java {
		_, routes := startExtensionFixture(t, dir, "--profile", "ci")
		shop, other, admin = routes["Serving shop"], routes["Serving other"], routes["Serving Runner admin"]
	} else {
		routes := startPlayback(t, 3, "--wiremock-dir", dir, "--profile", "ci", "--admin-port=-1")
		shop, other, admin = routes["shop"], routes["other"], routes["Runner admin"]
	}
	call := func(method, path, body string, want int) string {
		t.Helper()
		req, err := http.NewRequest(method, shop+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s got %d: %s (%v)", method, path, res.StatusCode, data, err)
		}
		if want == 400 || want == 500 {
			if res.Header.Get("X-Result") != "" || !bytes.Contains(data, []byte(`"code":103`)) {
				t.Fatal(res.Header, string(data))
			}
		}
		return string(data)
	}
	call("GET", "/unknown", "", 400)
	call("POST", "/buy?qty=0", `{"sku":"box"}`, 400)
	call("POST", "/buy?qty=1", `{}`, 400)
	call("POST", "/buy?qty=1", `{"sku":1}`, 400)
	if got := call("POST", "/buy?qty=1", `{"sku":"box"}`, 201); got != `{"sku":"box"}` {
		t.Fatal(got)
	}
	call("POST", "/buy?qty=1", `{"sku":"box"}`, 404)
	call("GET", "/price", "", 500)
	playbackRequest(t, "GET", other+"/price", "", 200)
	reload := func(code int) string {
		t.Helper()
		return playbackRequest(t, "POST", admin+"/v1/serve/reload", "", code)
	}
	if got := reload(200); strings.Contains(got, "reloaded") {
		t.Fatal(got)
	}
	writePlayback(t, dir, "shop/openapi.yaml", "openapi: broken-secret")
	if got := reload(500); strings.Contains(got, "broken-secret") {
		t.Fatal(got)
	}
	call("POST", "/buy?qty=1", `{"sku":"box"}`, 404)
	call("GET", "/price", "", 500)
	if err := os.Remove(filepath.Join(dir, "shop", "openapi.yaml")); err != nil {
		t.Fatal(err)
	}
	reload(500)
	call("GET", "/unknown", "", 400)
	writePlayback(t, dir, "shop/openapi.yaml", strings.Replace(runnerContract, "type: number", "type: string", 1))
	if got := reload(200); !strings.Contains(got, "reloaded") {
		t.Fatal(got)
	}
	if got := call("GET", "/price", "", 200); got != `"five"` {
		t.Fatal(got)
	}
}

func TestPlaybackOpenAPIModes(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "shop/stub-mappings.yaml", runnerContractMappings)
	var warnings bytes.Buffer
	prepare := func(mode string) (*runnerPlan, error) {
		warnings.Reset()
		writePlayback(t, dir, "wiremock.yaml", "services: {shop: {port: -1, open_api: {validation_mode: "+mode+"}}}")
		return preparePlayback(playbackConfig{manifest: filepath.Join(dir, "wiremock.yaml")}, &warnings)
	}
	for _, mode := range []string{"hard", "soft", "typo"} {
		if _, err := prepare(mode); err == nil {
			t.Fatal(mode)
		}
	}
	writePlayback(t, dir, "shop/openapi.yaml", "not a contract")
	if _, err := prepare("none"); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare("hard"); err == nil {
		t.Fatal("invalid contract enabled")
	}
	writePlayback(t, dir, "shop/openapi.yaml", runnerContract)
	if _, err := prepare("typo"); err == nil {
		t.Fatal("unknown validation mode")
	}
	plan, err := prepare("soft")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{{"GET", "/price", "", 200}, {"POST", "/buy?qty=customer-secret", `{"sku":"ok"}`, 201}} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		plan.group.services[0].ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	log := warnings.String()
	if !strings.Contains(log, "OpenAPI request") || !strings.Contains(log, "OpenAPI response") || strings.Contains(log, "customer-secret") {
		t.Fatal(log)
	}
}

func TestPlaybackOpenAPIWatchAndProfile(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services: {shop: {port: -1, open_api: {validation_mode: hard}}}")
	writePlayback(t, dir, "wiremock-dev.yaml", "services: {shop: {open_api: {validation_mode: none}}}")
	writePlayback(t, dir, "shop/stub-mappings.yaml", runnerContractMappings)
	// An explicit opt-out does not require a local document.
	dev := startPlayback(t, 1, "--wiremock-dir", dir, "-p", "dev")["shop"]
	playbackRequest(t, "GET", dev+"/price", "", 200)
	writePlayback(t, dir, "shop/openapi.yaml", runnerContract)
	base := startPlayback(t, 1, "--wiremock-dir", dir, "--watch")["shop"]
	playbackRequest(t, "GET", base+"/price", "", 500)
	writePlayback(t, dir, "shop/openapi.yaml", strings.Replace(runnerContract, "type: number", "type: string", 1))
	client := &http.Client{Timeout: 2 * time.Second}
	for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
		res, err := client.Get(base + "/price")
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode == 200 && string(body) == `"five"` {
			return
		}
		if res.StatusCode != 500 {
			t.Fatal(res.StatusCode, string(body))
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("watch did not load the updated contract")
}

func TestPlaybackOpenAPIRejectsUnsupportedContracts(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "wiremock.yaml")
	writePlayback(t, dir, "shop/stub-mappings.yaml", runnerContractMappings)
	writePlayback(t, dir, "wiremock.yaml", "services: {shop: {port: -1, type: gRPC, open_api: {validation_mode: hard}}}")
	if _, err := loadRecorderManifest(config, ""); err == nil {
		t.Fatal("accepted gRPC OpenAPI validation")
	}
	writePlayback(t, dir, "wiremock.yaml", "services: {shop: {port: -1, open_api: {validation_mode: hard}}}")
	for _, doc := range []string{strings.Repeat(" ", documentLimit+1), strings.Replace(runnerContract, "schema: {type: number}", "schema: {$ref: 'other.yaml#/schema'}", 1)} {
		writePlayback(t, dir, "shop/openapi.yaml", doc)
		if _, err := preparePlayback(playbackConfig{manifest: config}, io.Discard); err == nil {
			t.Fatal("invalid document accepted")
		}
	}
}
