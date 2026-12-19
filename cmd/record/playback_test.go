package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const playbackYAML = `mappings:
  - request:
      method: GET
      url: /orders/a%2Fb?q=x
    response:
      status: 201
      headers:
        X-Backend: local
      body: '{{request.method}} {{request.url}}'
      transformers: [response-template]
  - scenarioName: Cart
    requiredScenarioState: Started
    newScenarioState: Full
    request: {method: POST, urlPath: /cart, bodyPatterns: [{equalTo: apple}]}
    response: {status: 202, body: added}
  - scenarioName: Cart
    requiredScenarioState: Full
    request: {method: GET, urlPath: /cart}
    response: {status: 200, body: full}
`

func writePlayback(t *testing.T, dir, name, data string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func startPlayback(t *testing.T, n int, args ...string) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() { err := runPlayback(ctx, args, writer, io.Discard); writer.CloseWithError(err); done <- err }()
	t.Cleanup(func() {
		cancel()
		reader.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("playback did not stop")
		}
	})
	lines := bufio.NewReader(reader)
	addresses := map[string]string{}
	for range n {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		name, base, ok := strings.Cut(strings.TrimSpace(line), " at ")
		if !ok || !strings.HasPrefix(name, "Serving ") {
			t.Fatal(line)
		}
		key := strings.TrimPrefix(name, "Serving ")
		if strings.HasPrefix(base, "https://") {
			key += " (TLS)"
		}
		addresses[key] = base
	}
	return addresses
}

func playbackRequest(t *testing.T, method, url, body string, status int) string {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		t.Fatalf("%s %s: %d %s, err %v", method, url, res.StatusCode, data, err)
	}
	return string(data)
}

func TestPlaybackLocalServicesAndProfile(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "")
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  first: {type: REST, name: Orders API, path: ./orders, port: 0}\n  other: {type: Unstructured, port: -1}\n")
	writePlayback(t, dir, "wiremock-dev.yaml", "services:\n  first: {port: -1}\n  other: {}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	writePlayback(t, dir, "other/stub-mappings.yaml", playbackYAML)
	urls := startPlayback(t, 2, "--wiremock-dir", dir, "--profile", "dev")
	a, b := urls["Orders API"], urls["other"]
	if a == "" || b == "" || a == b {
		t.Fatal(urls)
	}
	if got := playbackRequest(t, "GET", a+"/orders/a%2Fb?q=x", "", 201); got != "GET /orders/a/b?q=x" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", a+"/orders/a/b?q=x", "", 404)
	playbackRequest(t, "POST", a+"/cart", "pear", 404)
	playbackRequest(t, "GET", a+"/cart", "", 404)
	if got := playbackRequest(t, "POST", a+"/cart", "apple", 202); got != "added" {
		t.Fatal(got)
	}
	if got := playbackRequest(t, "GET", a+"/cart", "", 200); got != "full" {
		t.Fatal(got)
	}
	playbackRequest(t, "GET", b+"/cart", "", 404)
	playbackRequest(t, "GET", a+"/api/v1/projects", "", 404)
}

func TestPlaybackStartupValidation(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "wiremock.yaml")
	writePlayback(t, dir, "ok/stub-mappings.yaml", playbackYAML)
	for _, bad := range []string{"{type: gRPC, port: 8181}", "{type: REST, path: ../other, port: 8080}", "{port: 70000}", "{port: -1}", "{port: -1, https: {port: -1}}"} {
		writePlayback(t, dir, "wiremock.yaml", fmt.Sprintf("services:\n  a: {port: -1, path: ok}\n  z: %s\n", bad))
		var output strings.Builder
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		err := runPlayback(ctx, []string{"--config", file}, &output, io.Discard)
		cancel()
		if err == nil || output.Len() > 0 {
			t.Fatal(bad, output.String(), err)
		}
	}
	for _, args := range [][]string{{"--config", file, "--wiremock-dir", dir}, {"--unknown"}, {"operand"}} {
		if _, err := parsePlayback(args, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
}

func TestPlaybackHTTPAndHTTPSShareScenario(t *testing.T) {
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	cert := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})...)
	dir := t.TempDir()
	writePlayback(t, dir, "server.pem", string(pair))
	writePlayback(t, dir, "cart/stub-mappings.yaml", playbackYAML)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  cart:\n    port: -1\n    https: {port: -1, certificate: {pem: server.pem}}\n")
	urls := startPlayback(t, 2, "--config", filepath.Join(dir, "wiremock.yaml"))
	playbackRequest(t, "POST", urls["cart"]+"/cart", "apple", 202)
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections()
	res, err := client.Get(urls["cart (TLS)"] + "/cart")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil || res.TLS == nil || res.StatusCode != 200 || string(data) != "full" {
		t.Fatal(string(data), err)
	}
}

func TestPlaybackShortProfile(t *testing.T) {
	t.Setenv("WMC_RUN_PROFILE", "other")
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: 0}\n")
	writePlayback(t, dir, "wiremock-dev.yaml", "services:\n  orders: {port: -1}\n")
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackYAML)
	base := startPlayback(t, 1, "--wiremock-dir", dir, "-p", "dev")["orders"]
	playbackRequest(t, "GET", base+"/orders/a%2Fb?q=x", "", 201)
	cfg, err := playbackFlags([]string{"-p=dev"}, io.Discard, true)
	if err != nil || cfg.profile != "dev" {
		t.Fatal(cfg, err)
	}
	for _, args := range [][]string{{"-p="}, {"-p", "../outside"}, {"-p", "dev", "--profile", "other"}, {"--profile", "dev", "-p", "dev"}} {
		if _, err := parsePlayback(args, io.Discard); err == nil {
			t.Fatal(args)
		}
	}
}
