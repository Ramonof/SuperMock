package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordLocalDestination(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer upstream.Close()
	dir := t.TempDir()
	config := filepath.Join(dir, "wiremock.yaml")
	if err := os.WriteFile(config, []byte("api: https://ignored.invalid\nservices:\n  orders: {path: data, project: 10}\n  billing: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ destination, option, value, folder string }{
		{"local:orders", "--wiremock-dir", dir, "data"},
		{"local:billing", "--config", config, "billing"},
	} {
		proxy, stop := startTestRecorder(t, []string{upstream.URL, "--to=" + tc.destination, tc.option, tc.value, "--reverse-proxy-port=0"})
		response, err := http.Get(proxy + "/path")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		stop()
		if response.StatusCode != 200 || response.Header.Get("X-SuperMock-Recording") != "created" {
			t.Fatal(response.StatusCode, response.Header)
		}
		expectBundleSize(t, filepath.Join(dir, tc.folder), 1)
	}
}

func TestRecordCloudDestinationAndAliases(t *testing.T) {
	o, err := parseOptions([]string{"--to=cloud:42", "https://example.org", "--api", "https://admin.example.org", "--reverse-proxy-port", "9001", "--client-certificate=cert.pem"}, io.Discard)
	if err != nil || o.project != 42 || o.port != 9001 || o.api != "https://admin.example.org" || o.target.URL != "https://example.org" || o.target.CertFile != "cert.pem" || o.bundle {
		t.Fatal(o, err)
	}
	config := writeManifest(t, "services:\n  rpc: {type: grpc}\n  bad: {path: ../other}\n")
	for _, args := range [][]string{
		{"--to="}, {"--to=cloud:0"}, {"--to=cloud:7", "--project=0"}, {"--to=cloud:7", "--out=dir"},
		{"--to=cloud:7", "--config", config}, {"--to=cloud:7", "--to=cloud:8"},
		{"--to=cloud:7", "--target=https://other.example"}, {"--to=cloud:7", "--port=3", "--reverse-proxy-port=2"},
		{"--to=cloud:7", "--cert=one", "--client-certificate=two"}, {"--to=local:missing", "--config", config},
		{"--to=local:rpc", "--config", config}, {"--to=local:bad", "--config", config},
		{"--to=local:bad", "--api=https://other.example", "--config", config},
		{"--to=local:bad", "--wiremock-dir=example", "--config", config},
	} {
		if _, err = parseOptions(append([]string{"https://example.org"}, args...), io.Discard); err == nil {
			t.Fatal("accepted", args)
		}
	}
}

func TestRecordSubcommandAndRandomPort(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("proxied")) }))
	defer upstream.Close()
	for _, options := range [][]string{{"-p", "random"}, {"--port=-1"}, {"--reverse-proxy-port", "0"}} {
		args := append([]string{"record", upstream.URL, "--out", t.TempDir()}, options...)
		base, stop := startTestRecorder(t, args)
		if got := playbackRequest(t, "GET", base+"/hello", "", 200); got != "proxied" {
			t.Fatal(got)
		}
		stop()
	}
	for _, bad := range [][]string{{"-p", "-2"}, {"--port=65536"}, {"--port="}, {"--port=0", "-p=random"}, {"--reverse-proxy-port=random", "-p=0"}} {
		if _, err := parseOptions(append([]string{"record", upstream.URL, "--out", "example"}, bad...), io.Discard); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestRecordManyShortProfileOverridesEnvironment(t *testing.T) {
	t.Setenv("WMC_RECORD_MANY_PROFILE", "other")
	cfg := writeManifest(t, "services: {one: {target: 'https://example.org', out: recordings}}")
	writeProfile(t, cfg, "services: {one: {port: 8123}}")
	args := []string{"record-many", "--config", cfg, "-p", "staging"}
	opts, err := parseServices(args, io.Discard)
	if err != nil || len(opts) != 1 || opts[0].port != 8123 {
		t.Fatal(opts, err)
	}
	if _, err = parseServices(append(args, "--profile=other"), io.Discard); err == nil {
		t.Fatal("duplicate profile accepted")
	}
}
