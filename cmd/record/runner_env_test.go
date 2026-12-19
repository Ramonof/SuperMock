package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunnerDefaultMode(t *testing.T) {
	for _, tc := range []struct {
		enabled, mode, want string
		bad                 bool
	}{
		{"", "", "", false}, {"true", "", "serve", false}, {"", "record-many", "record-many", false},
		{"true", "serve", "serve", false}, {"false", "serve", "", false}, {"true", "unknown", "", true}, {"???", "serve", "", true},
	} {
		t.Setenv("WMC_RUNNER_ENABLED", tc.enabled)
		t.Setenv("WMC_DEFAULT_MODE", tc.mode)
		got, err := runnerMode()
		if got != tc.want || (err != nil) != tc.bad {
			t.Fatal(tc, got, err)
		}
	}
	t.Setenv("WMC_RUNNER_ENABLED", "true")
	t.Setenv("WMC_DEFAULT_MODE", "invalid")
	if err := runCommand(nil, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "WMC_DEFAULT_MODE") {
		t.Fatal(err)
	}
	if err := runCommand([]string{"run", "--admin-port=-2"}, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "invalid admin port") {
		t.Fatal(err)
	}
}
func TestRunnerServeEnvironment(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("WMC_RUN_CONFIG", "")
	t.Setenv("WMC_RUN_WIREMOCK_DIR", dir)
	t.Setenv("WMC_RUN_PROFILE", "staging")
	t.Setenv("WMC_RUN_WATCH", "true")
	t.Setenv("WMC_ADMIN_PORT", "9999")
	cfg, err := playbackFlags(nil, io.Discard, true)
	if err != nil || cfg.manifest != filepath.Join(dir, "wiremock.yaml") || cfg.adminPort != 9999 || cfg.profile != "staging" || !cfg.watch {
		t.Fatal(cfg, err)
	}
	t.Setenv("WMC_RUN_WATCH", "invalid")
	t.Setenv("WMC_ADMIN_PORT", "invalid")
	cfg, err = playbackFlags([]string{"--config", "local.yaml", "--profile=dev", "-w=false", "--admin-port=-1"}, io.Discard, true)
	if err != nil || cfg.manifest != "local.yaml" || cfg.adminPort != -1 || cfg.profile != "dev" || cfg.watch {
		t.Fatal(cfg, err)
	}
	if _, err := playbackFlags(nil, io.Discard, true); err == nil || !strings.Contains(err.Error(), "WMC_RUN_WATCH") {
		t.Fatal(err)
	}
	t.Setenv("WMC_RUN_WATCH", "false")
	if _, err := playbackFlags(nil, io.Discard, true); err == nil || !strings.Contains(err.Error(), "WMC_ADMIN_PORT") {
		t.Fatal(err)
	}
	cfg, err = parsePlayback(nil, io.Discard)
	if err != nil || cfg.adminPort != 0 {
		t.Fatal(cfg, err)
	}
}

func TestRunnerRecordManyEnvironment(t *testing.T) {
	cfg := writeManifest(t, "services:\n  orders: {out: orders, target: 'https://prod.example'}\n  cart: {out: cart, target: 'https://cart.example'}\n")
	writeProfile(t, cfg, "services:\n  orders: {target: 'https://stage.example'}\n  cart: {}\n")
	t.Setenv("WMC_RECORD_MANY_CONFIG", cfg)
	t.Setenv("WMC_RECORD_MANY_WIREMOCK_DIR", "")
	t.Setenv("WMC_RECORD_MANY_PROFILE", "staging")
	t.Setenv("WMC_RECORD_MANY_INCLUDE_SERVICES", "orders")
	t.Setenv("WMC_RECORD_MANY_MAX_BATCH_BYTES", "128MB")
	t.Setenv("WMC_RECORD_MANY_MAX_BATCH_REQUESTS", "20")
	t.Setenv("WMC_RECORD_MANY_LOCAL", "true")
	t.Setenv("WMC_RECORD_MANY_IMPORT_CONFIG_FILE", "")
	opts, err := parseServices([]string{"record-many"}, io.Discard)
	if err != nil || len(opts) != 2 || !opts[0].forwardOnly || opts[1].forwardOnly || !opts[1].bundle || opts[1].bytes != 128000000 || opts[1].requests != 20 || opts[1].target.URL != "https://stage.example" {
		t.Fatal(opts, err)
	}
	t.Setenv("WMC_RECORD_MANY_MAX_BATCH_BYTES", "broken")
	if _, err := parseServices([]string{"record-many"}, io.Discard); err == nil || !strings.Contains(err.Error(), "WMC_RECORD_MANY_MAX_BATCH_BYTES") {
		t.Fatal(err)
	}
	opts, err = parseServices([]string{"record-many", "--max-batch-bytes", "8 KiB", "--local=false", "--include-services", "cart"}, io.Discard)
	if err != nil || len(opts) != 2 || opts[0].forwardOnly || !opts[1].forwardOnly || opts[0].bytes != 8192 || opts[0].bundle {
		t.Fatal(opts, err)
	}
	// The original 'many' command remains independent of Runner deployment settings.
	opts, err = parseServices([]string{"many", "--config", cfg}, io.Discard)
	if err != nil || len(opts) != 2 || opts[0].forwardOnly || opts[1].bytes != 0 || opts[1].target.URL != "https://prod.example" {
		t.Fatal(opts, err)
	}
}
