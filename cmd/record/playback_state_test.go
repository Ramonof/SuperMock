package main

import (
	"strings"
	"testing"
)

func TestPlaybackStateReloadAndIsolation(t *testing.T) {
	const bundle = `mappings:
  - request: {method: POST, urlPathTemplate: '/cart/{session}'}
    serveEventListeners:
      - name: change-state
        parameters:
          operations:
            - {operation: REQUEST_VAR, key: label, value: '{{request.body}}!'}
            - {operation: SET, context: '{{request.path.session}}', key: item, value: '{{label}}'}
    response: {status: 201}
  - request:
      method: GET
      urlPathTemplate: '/cart/{session}'
      customMatcher:
        name: require-state
        parameters:
          requirements:
            - {context: '{{request.path.session}}', key: item, matches: '.+!'}
    response: {body: "{{state 'item' context=request.path.session}}", transformers: [response-template]}
  - request: {method: DELETE, urlPathTemplate: '/cart/{session}'}
    serveEventListeners:
      - name: change-state
        parameters:
          operations:
            - {operation: DELETE_CONTEXT, context: '{{request.path.session}}'}
    response: {status: 204}
`
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  one: {port: -1}\n  two: {port: -1}\n")
	for _, service := range []string{"one", "two"} {
		writePlayback(t, dir, service+"/stub-mappings.yaml", bundle)
	}
	routes := startPlayback(t, 3, "--wiremock-dir", dir, "--admin-port=-1")
	one, two, admin := routes["one"]+"/cart/", routes["two"]+"/cart/", routes["Runner admin"]+"/v1/serve/reload"
	playbackRequest(t, "POST", one+"A", "tea", 201)
	playbackRequest(t, "GET", one+"B", "", 404)
	playbackRequest(t, "GET", two+"A", "", 404)
	playbackRequest(t, "POST", two+"A", "milk", 201)
	check := func(url, want string) {
		t.Helper()
		if got := playbackRequest(t, "GET", url, "", 200); got != want {
			t.Fatal(got)
		}
	}
	playbackRequest(t, "POST", admin, "", 200)
	check(one+"A", "tea!")
	writePlayback(t, dir, "one/stub-mappings.yaml", strings.Replace(bundle, "operation: SET", "operation: INVALID", 1))
	playbackRequest(t, "POST", admin, "", 500)
	check(one+"A", "tea!")
	writePlayback(t, dir, "one/stub-mappings.yaml", strings.Replace(bundle, "status: 201", "status: 202", 1))
	playbackRequest(t, "POST", admin, "", 200)
	playbackRequest(t, "GET", one+"A", "", 404)
	check(two+"A", "milk!")
	playbackRequest(t, "DELETE", two+"A", "", 204)
	playbackRequest(t, "GET", two+"A", "", 404)
}
