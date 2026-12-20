package main

import (
	"bytes"
	"errors"
	"flag"
	"runtime/debug"
	"strings"
	"testing"
)

func TestCLIHelpEveryCommand(t *testing.T) {
	testConfig(t)
	t.Setenv("WMC_API_ENDPOINT", "invalid")
	t.Setenv("WMC_API_TOKEN", "hidden-value")
	t.Setenv("WMC_MODE", "invalid")
	for _, opt := range []string{"-h", "--help"} {
		var root bytes.Buffer
		if err := runCommand([]string{opt}, &root, &root); err != nil || !strings.Contains(root.String(), "SuperMock CLI") {
			t.Fatal(root.String(), err)
		}
		for _, cmd := range cliCommands {
			if !strings.Contains(root.String(), cmd.name) {
				t.Fatal("missing", cmd.name)
			}
			for _, action := range append([]string{""}, strings.Fields(cmd.actions)...) {
				args := append(strings.Fields(cmd.name+" "+action), opt)
				var buf bytes.Buffer
				err := runCommand(args, &buf, &buf)
				if err != nil && !errors.Is(err, flag.ErrHelp) || buf.Len() == 0 || strings.Contains(buf.String(), "hidden-value") {
					t.Fatalf("%v: %q %v", args, buf.String(), err)
				}
				if action == "" {
					for _, sub := range strings.Fields(cmd.actions) {
						if !strings.Contains(buf.String(), sub) {
							t.Fatal(cmd.name, sub)
						}
					}
				}
			}
		}
	}
}

func TestCLIHelpLiteralValue(t *testing.T) {
	testConfig(t)
	var buf bytes.Buffer
	if err := runCommand([]string{"config", "set", "api_token", "--help"}, &buf, &buf); err != nil {
		t.Fatal(err)
	}
	cfg, err := readCLIConfig()
	if err != nil || cfg.Token != "--help" {
		t.Fatal("help consumed a config value", err)
	}
}

func TestCLIVersion(t *testing.T) {
	t.Setenv("WMC_API_ENDPOINT", "invalid")
	if buildVersion(nil) != "dev" || buildVersion(&debug.BuildInfo{Main: debug.Module{Version: "v0.1.2"}}) != "v0.1.2" {
		t.Fatal("unexpected build version")
	}
	info := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: []debug.BuildSetting{{Key: "vcs.modified", Value: "true"}, {Key: "vcs.revision", Value: "0123456789abcdef"}}}
	if got := buildVersion(info); got != "dev+0123456789ab.dirty" {
		t.Fatal(got)
	}
	for _, cmd := range append([]cliCommand{{}}, cliCommands...) {
		for _, action := range append([]string{""}, strings.Fields(cmd.actions)...) {
			for _, opt := range []string{"--version", "-V"} {
				args := append(strings.Fields(cmd.name+" "+action), opt)
				var buf bytes.Buffer
				if err := runCommand(args, &buf, &buf); err != nil || buf.String() != "SuperMock CLI "+cliVersion+"\n" {
					t.Fatalf("%v: %q %v", args, buf.String(), err)
				}
			}
		}
	}
	for _, args := range [][]string{{"config", "set", "api_token", "--version"}, {"record", "--out", "-V"}, {"unknown", "--version"}, {"mock-apis", "unknown", "-V"}} {
		if handled, _ := commandInfo(args, &bytes.Buffer{}); handled {
			t.Fatal("version swallowed", args)
		}
	}
}
