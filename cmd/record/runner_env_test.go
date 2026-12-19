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
