package main

import (
	"bytes"
	"errors"
	"flag"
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
