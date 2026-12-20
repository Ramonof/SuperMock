package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerValuesPrecedence(t *testing.T) {
	root := t.TempDir()
	prev, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(prev); err != nil {
			t.Error(err)
		}
	})
	for _, key := range []string{"WMC_VALUES_CONFIG_FILE", "WMC_RUN_PROFILE", "WMC_RUN_WATCH", "WMC_RUN_CONFIG", "WMC_RUN_WIREMOCK_DIR", "WMC_RUN_REQUEST_LOG_LEVEL"} {
		t.Setenv(key, "")
	}
	if _, err := parsePlayback(nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	writePlayback(t, root, ".wiremock/config.yaml", "run: {wiremock_dir: original, profile: dev, watch: true, request_log_level: full}\n")
	writePlayback(t, root, "other/config.yaml", "run: {watch: false}\n")
	cfg, err := parsePlayback([]string{"--wiremock-dir=other"}, io.Discard)
	if err != nil || cfg.manifest != filepath.Join("other", "wiremock.yaml") || !cfg.watch || cfg.profile != "dev" || cfg.requestLogLevel != "full" {
		t.Fatal(cfg, err)
	}
	t.Setenv("WMC_RUN_CONFIG", "env.yaml")
	t.Setenv("WMC_RUN_WATCH", "false")
	t.Setenv("WMC_RUN_PROFILE", "env")
	cfg, err = parsePlayback(nil, io.Discard)
	if err != nil || cfg.manifest != "env.yaml" || cfg.watch || cfg.profile != "env" {
		t.Fatal(cfg, err)
	}
	cfg, err = parsePlayback([]string{"--wiremock-dir=cli", "-p", "prod", "-w", "-q"}, io.Discard)
	if err != nil || cfg.manifest != filepath.Join("cli", "wiremock.yaml") || !cfg.watch || cfg.profile != "prod" || cfg.requestLogLevel != "off" {
		t.Fatal(cfg, err)
	}
}

func TestRunnerValuesRecordingAndMode(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  a: {target: 'https://example.org', out: a}\n  b: {target: 'https://example.org', out: b}\n")
	for _, key := range []string{"CONFIG", "WIREMOCK_DIR", "MAX_BATCH_BYTES", "MAX_BATCH_REQUESTS", "INCLUDE_SERVICES", "LOCAL", "PROFILE", "IMPORT_CONFIG_FILE"} {
		t.Setenv("WMC_RECORD_MANY_"+key, "")
	}
	path := writeManifest(t, fmt.Sprintf(`record_many:
  wiremock_dir: %q
  local: true
  include_services: a
  max_batch_bytes: 8 KiB
  max_batch_requests: 10
record:
  reverse_proxy_port: 9000
  request_log_level: summary
  max_batch_requests: 5
`, dir))
	t.Setenv("WMC_VALUES_CONFIG_FILE", path)
	t.Setenv("WMC_RECORD_MANY_MAX_BATCH_BYTES", "16 KiB")
	opt, err := parseServices([]string{"record-many", "--batch-size=2"}, io.Discard)
	if err != nil || len(opt) != 2 || !opt[0].bundle || !opt[1].forwardOnly || opt[0].requests != 2 || opt[0].bytes != 16384 {
		t.Fatal(opt, err)
	}
	mode := modeRequest{Mode: "record-many", Config: map[string]string{"wiremock-dir": dir}}
	if _, err := mode.prepare(io.Discard); err != nil {
		t.Fatal(err)
	}
	mode.Config["wiremock-dir"] = t.TempDir()
	if _, err := mode.prepare(io.Discard); err == nil || !strings.Contains(err.Error(), "unconfigured") {
		t.Fatal(err)
	}
	o, err := parseOptions([]string{"record", "https://example.org", "--out", dir, "-p", "random"}, io.Discard)
	if err != nil || o.requests != 5 || o.port != 0 || o.requestLog.level != "summary" {
		t.Fatal(o.port, err)
	}
}

func TestRunnerValuesInvalid(t *testing.T) {
	t.Setenv("WMC_VALUES_CONFIG_FILE", filepath.Join(t.TempDir(), "missing"))
	if _, err := parsePlayback(nil, io.Discard); err == nil {
		t.Fatal("missing explicit file")
	}
	t.Setenv("WMC_RUN_WATCH", "")
	for _, input := range []string{"run: [secret]", "run: {watch: secret}", "run: {watch: [secret]}", "run: {watch: true, watch: false}", "run: {watch: true}\n---\nrun: {}", "run: {watch: secret"} {
		t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, input))
		if _, err := parsePlayback(nil, io.Discard); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal(err)
		}
	}
}

func TestImportValuesFile(t *testing.T) {
	store, api := importServer(t)
	t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, "import: {to: 42}"))
	t.Setenv("WMC_IMPORT_TO", "")
	root := t.TempDir()
	writePlayback(t, root, "mapping.json", singleImport)
	if err := runCommand([]string{"import", filepath.Join(root, "mapping.json"), "--api", api}, io.Discard, io.Discard); err != nil || len(store.saved) != 1 {
		t.Fatal(store.sizes, err)
	}
}

func TestPlaybackTransferConfig(t *testing.T) {
	for _, mode := range []string{"run", "serve"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, "run: {disable_gzip: true, use_chunked_encoding: body_file}\n"))
			t.Setenv("WMC_RUN_DISABLE_GZIP", "")
			t.Setenv("WMC_RUN_USE_CHUNKED_ENCODING", "")
			check := func(disabled bool, policy string, args ...string) {
				t.Helper()
				cfg, err := playbackFlags(args, io.Discard, mode == "serve")
				if err != nil || cfg.disableGzip != disabled || cfg.chunked != policy {
					t.Fatalf("disable-gzip=%t policy=%q err=%v", cfg.disableGzip, cfg.chunked, err)
				}
			}
			check(true, "body_file")
			t.Setenv("WMC_RUN_DISABLE_GZIP", "false")
			t.Setenv("WMC_RUN_USE_CHUNKED_ENCODING", "never")
			check(false, "never")
			check(true, "always", "--disable-gzip", "--use-chunked-encoding=always")
			t.Setenv("WMC_RUN_USE_CHUNKED_ENCODING", "invalid")
			if _, err := playbackFlags(nil, io.Discard, mode == "serve"); err == nil || !strings.Contains(err.Error(), "use-chunked-encoding") {
				t.Fatal(err)
			}
			t.Setenv("WMC_RUN_DISABLE_GZIP", "invalid")
			if _, err := playbackFlags(nil, io.Discard, mode == "serve"); err == nil || !strings.Contains(err.Error(), "WMC_RUN_DISABLE_GZIP") {
				t.Fatal(err)
			}
			check(false, "never", "--disable-gzip=false", "--use-chunked-encoding=never")
			t.Setenv("WMC_RUN_DISABLE_GZIP", "")
			t.Setenv("WMC_RUN_USE_CHUNKED_ENCODING", "")
			t.Setenv("WMC_VALUES_CONFIG_FILE", writeManifest(t, "run: {use_chunked_encoding: [always, never]}\n"))
			if _, err := playbackFlags(nil, io.Discard, mode == "serve"); err == nil || !strings.Contains(err.Error(), "run.use_chunked_encoding") {
				t.Fatal(err)
			}
		})
	}
}
