package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunnerExtensionsOptIn(t *testing.T) {
	for _, args := range [][]string{{"--wiremock-jar="}, {"--wiremock-jar", "a.jar", "--wiremock-jar", "b.jar"}} {
		if _, err := playbackFlags(args, io.Discard, true); err == nil {
			t.Fatal(args)
		}
	}
	if _, err := playbackFlags([]string{"--wiremock-jar", "untrusted.jar"}, io.Discard, false); err == nil {
		t.Fatal("run enabled extensions")
	}
	if _, err := (modeRequest{Mode: "serve", Config: map[string]string{"wiremock-jar": "untrusted.jar"}}).prepare(io.Discard); err == nil {
		t.Fatal("HTTP mode switch enabled local code")
	}
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	writePlayback(t, dir, "extensions/untrusted.jar", "not executable")
	cfg, err := playbackFlags([]string{"--wiremock-dir", dir}, io.Discard, true)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := preparePlayback(cfg, io.Discard)
	if err != nil || plan.group.extensions != nil {
		t.Fatal("must ignore extensions by default", err)
	}
	cfg.coreJar = filepath.Join(dir, "missing.jar")
	if _, err = preparePlayback(cfg, io.Discard); err == nil {
		t.Fatal("accepted missing runtime")
	}
}

func startExtensionFixture(t *testing.T, dir string, extra ...string) (context.Context, map[string]string) {
	t.Helper()
	return startExtensionFixtureWith(t, dir, nil, extra...)
}

func buildExtensionFixture(t *testing.T, dir string, plugins []string, withFactory bool) string {
	t.Helper()
	jar := os.Getenv("SUPERMOCK_TEST_WIREMOCK_JAR")
	if jar == "" {
		t.Skip("set SUPERMOCK_TEST_WIREMOCK_JAR and JAVA_HOME for the JVM integration test")
	}
	t.Setenv("WMC_API_TOKEN", "private-environment-value")
	classes := filepath.Join(dir, "classes")
	const service = "META-INF/services/com.github.tomakehurst.wiremock.extension."
	writePlayback(t, classes, service+"Extension", strings.Join(append([]string{"fixture.Fixture$Filter"}, plugins...), "\n")+"\n")
	if withFactory {
		writePlayback(t, classes, service+"ExtensionFactory", "fixture.Fixture\n")
	}
	build := func(tool string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(os.Getenv("JAVA_HOME"), "bin", tool), args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", tool, err, out)
		}
	}
	build("javac", "-proc:none", "-cp", jar, "-d", classes, "testdata/extensions/Fixture.java")
	if err := os.Mkdir(filepath.Join(dir, "extensions"), 0700); err != nil {
		t.Fatal(err)
	}
	build("jar", "cf", filepath.Join(dir, "extensions", "trusted.jar"), "-C", classes, ".")
	return jar
}

func startExtensionFixtureWith(t *testing.T, dir string, plugins []string, extra ...string) (context.Context, map[string]string) {
	t.Helper()
	jar := buildExtensionFixture(t, dir, plugins, true)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := runPlaybackMode(ctx, append([]string{"--wiremock-jar", jar, "--wiremock-dir", dir}, extra...), writer, os.Stderr, true)
		writer.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		reader.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("extension process did not stop")
		}
	})
	lines := bufio.NewReader(reader)
	routes := map[string]string{}
	for range 3 {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		name, addr, ok := strings.Cut(strings.TrimSpace(line), " at ")
		if !ok {
			t.Fatal(line)
		}
		routes[name] = addr
	}
	return ctx, routes
}

func TestRunnerExtensionsWithWireMock(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n  billing: {port: -1}\n")
	const bundle = `mappings:
  - request:
      method: GET
      url: /item
      customMatcher: {name: fixture-header}
    response:
      status: 200
      body: first
      transformers: [fixture-transform]
  - request:
      method: POST
      urlPath: /binary
      bodyPatterns: [{equalTo: payload}]
      queryParameters: {q: {equalTo: one}}
      cookies: {session: {equalTo: two}}
    response: {status: 201, base64Body: AP8B}
  - request: {method: GET, urlPath: /helper}
    response:
      status: 200
      body: '{{fixture-label fixture.prefix request.query.id}}'
      transformers: [response-template]
  - request: {method: GET, url: /from-file}
    response: {status: 200, bodyFileName: pages/item.txt, transformers: [fixture-transform]}
  - request: {method: GET, url: /empty}
    response: {fault: EMPTY_RESPONSE}
  - request: {method: GET, url: /broken}
    response: {fault: MALFORMED_RESPONSE_CHUNK}
  - request: {method: GET, url: /noise}
    response: {fault: RANDOM_DATA_THEN_CLOSE}
  - request: {method: GET, url: /reset}
    response: {fault: CONNECTION_RESET_BY_PEER}
  - request: {method: ANY, url: /paced}
    response:
      status: 200
      body: abcdef
      chunkedDribbleDelay: {numberOfChunks: 3, totalDuration: 90}
  - request: {method: GET, url: /plain}
    response: {status: 200, body: first}
`
	writePlayback(t, dir, "orders/stub-mappings.yaml", bundle)
	writePlayback(t, dir, "billing/stub-mappings.yaml", bundle)
	writePlayback(t, dir, "orders/__files/pages/item.txt", "order")
	writePlayback(t, dir, "billing/__files/pages/item.txt", "bill")
	ctx, routes := startExtensionFixture(t, dir)
	base, admin := routes["Serving orders"], routes["Serving Runner admin"]
	for range 3 {
		if got := playbackRequest(t, "GET", base+"/plain", "", 200); got != "first" {
			t.Fatal(got)
		}
	}
	if !readFixtureHistory(t, base, 0).Disabled {
		t.Fatal("journal should require explicit opt-in")
	}
	var counts struct{ Served int }
	stats := playbackRequest(t, "GET", base+"/__admin/stats", "", 200)
	if json.Unmarshal([]byte(stats), &counts) != nil || counts.Served != 3 {
		t.Fatal(stats)
	}
	other := playbackRequest(t, "GET", routes["Serving billing"]+"/__admin/stats", "", 200)
	if json.Unmarshal([]byte(other), &counts) != nil || counts.Served != 0 {
		t.Fatal("shared extension state between services", other)
	}
	if got := playbackRequest(t, "GET", base+"/helper?id=42", "", 200); got != "item:42" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/from-file", "", 200); got != "changed:order" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "orders/__files/pages/item.txt", "update")
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	if got := playbackRequest(t, "GET", base+"/from-file", "", 200); got != "changed:update" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", routes["Serving billing"]+"/from-file", "", 200); got != "changed:bill" {
		t.Fatal(got)
	}
	testExtensionFaults(t, strings.TrimPrefix(base, "http://"))
	start := time.Now()
	paced, err := http.Get(base + "/paced")
	if err != nil {
		t.Fatal(err)
	}
	chunked, err := io.ReadAll(paced.Body)
	paced.Body.Close()
	if err != nil || string(chunked) != "abcdef" || len(paced.TransferEncoding) != 1 || paced.TransferEncoding[0] != "chunked" || time.Since(start) < 90*time.Millisecond {
		t.Fatal(paced.StatusCode, paced.TransferEncoding, string(chunked), err)
	}
	head, err := http.Head(base + "/paced")
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.ContentLength != 6 {
		t.Fatal(head.ContentLength)
	}
	binary, err := http.NewRequestWithContext(ctx, "POST", base+"/binary?q=one", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	binary.AddCookie(&http.Cookie{Name: "session", Value: "two"})
	bin, err := http.DefaultClient.Do(binary)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(bin.Body)
	bin.Body.Close()
	if err != nil || bin.StatusCode != 201 || string(raw) != "\x00\xff\x01" {
		t.Fatal(bin.StatusCode, string(raw), err)
	}
	playbackRequest(t, "GET", base+"/__admin/mappings", "", 404)
	playbackRequest(t, "POST", base+"/__admin/reset", "", 404)
	playbackRequest(t, "GET", base+"/stop", "", 204)
	playbackRequest(t, "GET", base+"/item", "", 404)
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/item", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Fixture", "yes")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 200 || string(data) != "changed:first" {
		t.Fatal(res.StatusCode, string(data), err)
	}
	for _, invalid := range []string{strings.Replace(bundle, "numberOfChunks: 3", "numberOfChunks: 0", 1), "mappings: [{request: {method: GET}}]", "mappings: [{request: {method: GET}, response: {proxyBaseUrl: 'http://127.0.0.1'}}]", "mappings: [{request: {method: GET}, response: {status: invalid}}]"} {
		writePlayback(t, dir, "orders/stub-mappings.yaml", invalid)
		playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
		if got := playbackRequest(t, "GET", base+"/plain", "", 200); got != "first" {
			t.Fatal(got)
		}
	}
	writePlayback(t, dir, "orders/stub-mappings.yaml", strings.ReplaceAll(bundle, "first", "second"))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	if got := playbackRequest(t, "GET", routes["Serving billing"]+"/plain", "", 200); got != "first" {
		t.Fatal("reloaded a different service", got)
	}
	if got := playbackRequest(t, "GET", base+"/plain", "", 200); got != "second" {
		t.Fatal(got)
	}
}

func testExtensionFaults(t *testing.T, addr string) {
	t.Helper()
	for _, path := range []string{"empty", "noise", "broken", "reset"} {
		conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, err = io.WriteString(conn, "GET /"+path+" HTTP/1.1\r\nHost: "+addr+"\r\nConnection: close\r\n\r\n")
		if err != nil {
			conn.Close()
			t.Fatal(err)
		}
		raw, err := io.ReadAll(conn)
		conn.Close()
		switch path {
		case "empty":
			if len(raw) != 0 || err != nil {
				t.Fatal(path, string(raw), err)
			}
		case "noise":
			if len(raw) == 0 || raw[0] != 0 || err != nil {
				t.Fatal(path, string(raw), err)
			}
		case "broken":
			res, parseErr := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
			if parseErr != nil || res.StatusCode != 200 {
				t.Fatal(path, string(raw), parseErr)
			}
			_, readErr := io.ReadAll(res.Body)
			res.Body.Close()
			if readErr == nil {
				t.Fatal("expected invalid chunk framing")
			}
		case "reset":
			reset := error(syscall.ECONNRESET)
			if runtime.GOOS == "windows" {
				reset = syscall.Errno(10054)
			}
			if !errors.Is(err, reset) || len(raw) != 0 {
				t.Fatal(path, string(raw), err)
			}
		}
	}
}

func TestRunnerExtensionsCSV(t *testing.T) {
	dir := setupLocalCSV(t)
	bundle := csvPlaybackBundle("stock") + `  - request:
      method: POST
      urlPathTemplate: /select/{code}
      customMatcher:
        name: data-exists
        parameters:
          id: stock
          query: >-
            sku = '{{request.path.code}}' AND qty = '{{jsonPath request.body "$.count"}}'
    response:
      body: '{{#each data.items}}{{sku}}-{{qty}}{{/each}}'
      transformers: [response-template, fixture-transform]
  - request:
      method: GET
      url: /filtered
      customMatcher:
        name: data-exists
        parameters: {id: stock, query: "sku = '{{request.headers.X-Product}}' AND qty = '{{request.cookies.quantity}}'"}
    response: {body: '{{fixture-label fixture.prefix data.items.[0].sku}}', transformers: [response-template]}
  - request:
      method: GET
      url: /cookies
      customMatcher:
        name: data-exists
        parameters: {id: stock, query: "sku = '{{request.cookies.item.[1]}}'"}
    response:
      body: '{{request.cookies.item}}/{{request.cookies.item.[1]}}/{{request.cookies.item.[2]}}/{{data.items.0.sku}}'
      transformers: [response-template]
  - request: {method: GET, url: /fallback, customMatcher: {name: data-exists, parameters: {id: stock, query: "qty > 500"}}}
    priority: 1
    response: {body: wrong}
  - request: {method: GET, url: /fallback}
    priority: 2
    response: {body: 'empty{{#each data.items}}{{sku}}{{/each}}', transformers: [response-template]}
`
	writePlayback(t, dir, "shop/stub-mappings.yaml", bundle)
	_, routes := startExtensionFixture(t, dir, "--watch")
	base, admin := routes["Serving shop"], routes["Serving Runner admin"]
	const first = `[{"note":"","price":7.25,"qty":12,"sku":"box"}]`
	checkOptionalCSV(t, base)
	for _, name := range []string{"Serving shop", "Serving other"} {
		if got := playbackRequest(t, "GET", routes[name]+"/stock?sku=box", "", 200); got != first {
			t.Fatal(name, got)
		}
		for _, path := range []string{"/stock?sku=small", "/unknown", "/missing", "/remote"} {
			playbackRequest(t, "GET", routes[name]+path, "", 404)
		}
	}
	req, err := http.NewRequest("GET", base+"/cookies", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Add("Cookie", "item=first; item=box")
	req.Header.Add("Cookie", "item=last")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	gotCookies, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || string(gotCookies) != "first/box/last/box" {
		t.Fatalf("repeated cookies: %d %.150s %v", resp.StatusCode, gotCookies, err)
	}
	if got := playbackRequest(t, "POST", base+"/select/box", `{"count":12}`, 200); got != "changed:box-12" {
		t.Fatal(got)
	}
	playbackRequest(t, "POST", base+"/select/box", `{"count":2}`, 404)
	if got := playbackRequest(t, "GET", base+"/filtered", "", 200); got != "item:box" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", base+"/fallback", "", 200); got != "empty" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "data-sources/stock.csv", "sku,qty,price,note\nbox,35,2,new\n")
	const updated = `[{"note":"new","price":2,"qty":35,"sku":"box"}]`
	for until := time.Now().Add(5 * time.Second); ; {
		got := playbackRequest(t, "GET", base+"/stock?sku=box", "", 200)
		if got == updated {
			break
		}
		if time.Now().After(until) {
			t.Fatal(got)
		}
		time.Sleep(40 * time.Millisecond)
	}
	if got := playbackRequest(t, "GET", routes["Serving other"]+"/stock?sku=box", "", 200); got != updated {
		t.Fatal(got)
	}
	for _, bad := range []string{strings.Replace(bundle, "qty > 2", "qty >", 1), strings.Replace(bundle, "qty > 2", "qty > 50", 1) + "  - request: {url: /bad}\n    response: {status: invalid}\n"} {
		writePlayback(t, dir, "shop/stub-mappings.yaml", bad)
		playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 500)
		if got := playbackRequest(t, "GET", base+"/stock?sku=box", "", 200); got != updated {
			t.Fatal("lost previous query", got)
		}
	}
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(bundle, "qty > 2", "qty > 50", 1))
	playbackRequest(t, "POST", admin+"/v1/serve/reload", "", 200)
	playbackRequest(t, "GET", base+"/stock?sku=box", "", 404)
}

func TestRunnerExtensionsMappingsLoader(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n  billing: {port: -1}\n")
	const file = "orders/stub-mappings.yaml"
	const bundle = `mappings:
  - request: {method: GET, url: /overlap}
    persistent: true
    response: {body: local}
`
	writePlayback(t, dir, file, bundle)
	writePlayback(t, dir, "billing/stub-mappings.yaml", "mappings: []\n")
	_, routes := startExtensionFixture(t, dir)
	orders, billing := routes["Serving orders"], routes["Serving billing"]
	reload := routes["Serving Runner admin"] + "/v1/serve/reload"
	check := func(base, loaded, overlap string) {
		t.Helper()
		for path, want := range map[string]string{"/from-loader": loaded, "/overlap": overlap} {
			if got := playbackRequest(t, "GET", base+path, "", 200); got != want {
				t.Fatalf("%s got %q want %q", path, got, want)
			}
		}
	}
	check(orders, "loaded-1", "local")
	check(billing, "loaded-1", "default")
	writePlayback(t, dir, file, strings.Replace(bundle, "body: local", "body: updated", 1))
	playbackRequest(t, "POST", reload, "", 200)
	check(orders, "loaded-2", "updated")
	check(billing, "loaded-1", "default")
	// This fails inside WireMock after the loader has run. Restore the
	// exact previously loaded defaults without invoking the loader again.
	writePlayback(t, dir, file, bundle+`  - id: 00000000-0000-4000-8000-000000000052
    request: {method: GET, url: /duplicate}
    response: {body: invalid}
`)
	playbackRequest(t, "POST", reload, "", 500)
	check(orders, "loaded-2", "updated")
	playbackRequest(t, "GET", orders+"/duplicate", "", 404)
	writePlayback(t, dir, file, "mappings: []\n")
	playbackRequest(t, "POST", reload, "", 200)
	check(orders, "loaded-4", "default")
}

func TestRunnerExtensionsScenarioRollback(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n  billing: {port: -1}\n")
	const file = "orders/stub-mappings.yaml"
	writePlayback(t, dir, file, playbackYAML)
	writePlayback(t, dir, "billing/stub-mappings.yaml", playbackYAML)
	_, routes := startExtensionFixture(t, dir)
	orders, billing := routes["Serving orders"], routes["Serving billing"]
	reload := routes["Serving Runner admin"] + "/v1/serve/reload"
	playbackRequest(t, "POST", orders+"/cart", "apple", 202)
	playbackRequest(t, "GET", orders+"/cart", "", 200)
	playbackRequest(t, "GET", billing+"/cart", "", 404)
	writePlayback(t, dir, file, playbackYAML+`  - name: reject-after-create
    request: {method: GET, url: /partial}
    response: {body: rejected}
`)
	playbackRequest(t, "POST", reload, "", 500)
	if got := playbackRequest(t, "GET", orders+"/cart", "", 200); got != "full" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", orders+"/partial", "", 404)
	playbackRequest(t, "GET", billing+"/cart", "", 404)
	writePlayback(t, dir, file, strings.Replace(playbackYAML, "body: full", "body: ready", 1))
	playbackRequest(t, "POST", reload, "", 200)
	playbackRequest(t, "GET", orders+"/cart", "", 404)
	playbackRequest(t, "POST", orders+"/cart", "apple", 202)
	if got := playbackRequest(t, "GET", orders+"/cart", "", 200); got != "ready" {
		t.Fatal(got)
	}
}

func TestRunnerExtensionsLoaderData(t *testing.T) {
	dir := setupLocalCSV(t)
	_, routes := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$DataLoader"})
	base, other := routes["Serving shop"], routes["Serving other"]
	reload := routes["Serving Runner admin"] + "/v1/serve/reload"
	checkFirst := func(addr string) {
		t.Helper()
		if got := playbackRequest(t, "POST", addr+"/loaded-data", "box", 200); got != "box-12" {
			t.Fatal(got)
		}
		playbackRequest(t, "POST", addr+"/loaded-data", "small", 404)
		playbackRequest(t, "GET", addr+"/stock?sku=box", "", 200)
		playbackRequest(t, "GET", addr+"/stock?sku=small", "", 404)
	}
	playbackRequest(t, "POST", base+"/loaded-data", strings.Repeat("x", (1<<20)+1), 413)
	playbackRequest(t, "POST", base+"/loaded-data", strings.Repeat("x", 1<<20), 404)
	checkFirst(base)
	writePlayback(t, dir, "shop/stub-mappings.yaml", strings.Replace(csvPlaybackBundle("stock"), "qty > 2", "qty < 3", 1))
	// The second loader run returns a malformed predicate. Neither the
	// generated rules nor the new YAML query should replace live ones.
	playbackRequest(t, "POST", reload, "", 500)
	checkFirst(base)
	playbackRequest(t, "POST", reload, "", 200)
	playbackRequest(t, "GET", base+"/stock?sku=small", "", 200)
	playbackRequest(t, "GET", base+"/stock?sku=box", "", 404)
	if got := playbackRequest(t, "POST", base+"/loaded-data", "small", 200); got != "small-2" {
		t.Fatal(got)
	}
	playbackRequest(t, "POST", base+"/loaded-data", "box", 404)
	checkFirst(other)
}

func TestRunnerExtensionsDeliveryEvents(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const bundle = `mappings:
  - request: {method: GET, url: /paced-events}
    response:
      status: 200
      body: abc
      chunkedDribbleDelay: {numberOfChunks: 3, totalDuration: 1200}
    postServeActions:
      fixture-action: {expected: /paced-events}
  - request: {method: GET, url: /fast}
    response: {status: 200, body: ready}
  - request: {method: GET, url: /listener-error}
    response: {status: 201, body: created}
`
	for _, service := range []string{"shop", "other"} {
		writePlayback(t, dir, service+"/stub-mappings.yaml", bundle)
	}
	_, routes := startExtensionFixture(t, dir)
	base := routes["Serving shop"]
	type stats struct{ Sent, Served, Actions, SendTime int }
	read := func() stats {
		t.Helper()
		var s stats
		if err := json.Unmarshal([]byte(playbackRequest(t, "GET", base+"/__admin/stats", "", 200)), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	open := func() *http.Response {
		t.Helper()
		res, err := http.Get(base + "/paced-events")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != 200 {
			t.Fatal(res.StatusCode)
		}
		return res
	}
	// The first flush exposes headers before the body arrives. A fast request
	// to the same JVM must be able to finish while this response is pending.
	slow := open()
	if got := read(); got != (stats{Sent: 1}) {
		t.Fatalf("at first flush: %+v", got)
	}
	playbackRequest(t, "GET", base+"/fast", "", 200)
	if got := read(); got != (stats{Sent: 2, Served: 1}) {
		t.Fatalf("while sending: %+v", got)
	}
	if body, err := io.ReadAll(slow.Body); err != nil || string(body) != "abc" {
		t.Fatal(string(body), err)
	}
	if got := read(); got.Sent != 2 || got.Served != 2 || got.Actions != 1 || got.SendTime < 1000 {
		t.Fatalf("finished: %+v", got)
	}
	if got := playbackRequest(t, "GET", base+"/listener-error", "", 201); got != "created" {
		t.Fatal(got)
	}
	aborted := open()
	aborted.Body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := read()
		if got.Sent == 4 && got.Served == 4 && got.Actions == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after disconnect: %+v", got)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunnerExtensionsGlobalSettingsListener(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  shop: {port: -1}\n  other: {port: -1}\n")
	const bundle = `mappings:
  - request: {method: GET, url: /mode}
    response: {status: 200, body: "{{request.headers.X-Mode}}", transformers: [response-template]}
`
	for _, service := range []string{"shop", "other"} {
		writePlayback(t, dir, service+"/stub-mappings.yaml", bundle)
	}
	_, urls := startExtensionFixtureWith(t, dir, []string{"fixture.Fixture$Settings"})
	base, other := urls["Serving shop"], urls["Serving other"]
	check := func(url, want string) {
		t.Helper()
		if got := playbackRequest(t, "GET", url+"/mode", "", 200); got != want {
			t.Fatalf("mode: got %q, want %q", got, want)
		}
	}
	set := func(old, next string) {
		t.Helper()
		raw := playbackRequest(t, "PUT", base+"/__admin/fixture-mode", next, 200)
		var changes struct{ Before, After string }
		if json.Unmarshal([]byte(raw), &changes) != nil || changes.Before != old || changes.After != next {
			t.Fatalf("settings events: %s", raw)
		}
		check(base, next)
		check(other, "default")
	}
	check(base, "default")
	set("default", "red")
	playbackRequest(t, "GET", base+"/__admin/settings", "", 404)
	playbackRequest(t, "PUT", base+"/__admin/settings", `{"extended":{"mode":"blue"}}`, 404)
	check(base, "red")
	writePlayback(t, dir, "shop/stub-mappings.yaml", bundle+"# updated mapping\n")
	playbackRequest(t, "POST", urls["Serving Runner admin"]+"/v1/serve/reload", "", 200)
	if got := playbackRequest(t, "GET", base+"/from-loader", "", 200); got != "loaded-2" {
		t.Fatal("bundle did not reload", got)
	}
	check(base, "red")
	set("red", "blue")
}
