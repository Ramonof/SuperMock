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

func TestRunnerExtensionsWithWireMock(t *testing.T) {
	jar := os.Getenv("SUPERMOCK_TEST_WIREMOCK_JAR")
	if jar == "" {
		t.Skip("set SUPERMOCK_TEST_WIREMOCK_JAR and JAVA_HOME for the JVM integration test")
	}
	t.Setenv("WMC_API_TOKEN", "private-environment-value")
	dir := t.TempDir()
	classes := filepath.Join(dir, "classes")
	const service = "META-INF/services/com.github.tomakehurst.wiremock.extension."
	writePlayback(t, classes, service+"Extension", "fixture.Fixture$Filter\n")
	writePlayback(t, classes, service+"ExtensionFactory", "fixture.Fixture\n")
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
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := runPlaybackMode(ctx, []string{"--wiremock-jar", jar, "--wiremock-dir", dir}, writer, os.Stderr, true)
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
	base, admin := routes["Serving orders"], routes["Serving Runner admin"]
	for range 3 {
		if got := playbackRequest(t, "GET", base+"/plain", "", 200); got != "first" {
			t.Fatal(got)
		}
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
