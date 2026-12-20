package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCLILogPrivateArguments(t *testing.T) {
	testConfig(t)
	dir := filepath.Join(t.TempDir(), "a", "logs")
	t.Setenv("WMC_LOG_DIR", dir)
	t.Setenv("WMC_CLIENT", "private-app")
	t.Setenv("WMC_API_TOKEN", "private-env")
	var diag bytes.Buffer
	for _, tc := range []struct {
		args  string
		fails bool
	}{
		{"config set api_token private-token", false},
		{"config get api_token", false},
		{"login --user private-user --api http://private-host", true},
		{"mock-apis private-action", true},
		{"--private-flag", true},
		{"--help", false},
	} {
		if err := invokeCLI(strings.Fields(tc.args), io.Discard, &diag); (err != nil) != tc.fails {
			t.Fatal(tc.args, err)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 || len(files) > 2 {
		t.Fatal(err, files)
	}
	var events []cliEvent
	for _, file := range files {
		raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil || bytes.Contains(raw, []byte("private")) {
			t.Fatal("private data in CLI log or unreadable log", err)
		}
		dec := json.NewDecoder(bytes.NewReader(raw))
		for dec.More() {
			var event cliEvent
			if err := dec.Decode(&event); err != nil || event.Time.IsZero() || event.DurationMS < 0 {
				t.Fatal(err)
			}
			events = append(events, event)
		}
	}
	if len(events) != 6 {
		t.Fatal(len(events))
	}
	for i, want := range []string{"config set", "config get", "login", "mock-apis", "record", "help"} {
		if events[i].Command != want || (events[i].Result == "error") != (i >= 2 && i <= 4) {
			t.Fatal(i, events[i])
		}
	}
}

func TestCLILogDirectoryAndFailure(t *testing.T) {
	t.Setenv("WMC_LOG_DIR", " ")
	dir, err := cliLogDirectory()
	base, baseErr := os.UserCacheDir()
	if (err != nil) != (baseErr != nil) || err == nil && dir != filepath.Join(base, "supermock", "logs") {
		t.Fatal(dir, err)
	}
	bad := filepath.Join(t.TempDir(), "unwritable")
	if err := os.WriteFile(bad, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("WMC_LOG_DIR", bad)
	var out, diag bytes.Buffer
	if err := invokeCLI([]string{"--version"}, &out, &diag); err != nil || !strings.Contains(out.String(), "SuperMock CLI") || !strings.Contains(diag.String(), "WMC_LOG_DIR") {
		t.Fatal(err, out.String(), diag.String())
	}
	if raw, err := os.ReadFile(bad); err != nil || string(raw) != "keep" {
		t.Fatal("overwrote file")
	}
}

func TestCLILogRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0600); err != nil {
		t.Fatal(err)
	}
	event := cliEvent{Time: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}
	if err := os.Symlink(target, filepath.Join(dir, "supermock-2026-12-20.jsonl")); err != nil {
		t.Skip(err)
	}
	if event.appendTo(dir) == nil {
		t.Fatal("accepted log symlink")
	}
	if stat, err := os.Stat(target); err != nil || stat.Size() != 0 {
		t.Fatal("wrote through symlink")
	}
}

func TestCLILogConcurrentAppend(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	const count = 12
	done := make(chan error, count)
	for i := 0; i < count; i++ {
		go func(i int) {
			done <- (cliEvent{Time: now, Command: "record", Result: "success", DurationMS: int64(i)}).appendTo(dir)
		}(i)
	}
	for range count {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, "supermock-2026-12-20.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var event cliEvent
		if err := json.Unmarshal(line, &event); err != nil || seen[event.DurationMS] {
			t.Fatal("invalid or duplicate log entry", err)
		}
		seen[event.DurationMS] = true
	}
	if len(seen) != count {
		t.Fatal("lost events", len(seen))
	}
}
