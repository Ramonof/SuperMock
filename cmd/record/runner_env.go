package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Keep standalone CLI invocation independent of the container's default mode.
func runnerMode() (string, error) {
	mode := os.Getenv("WMC_DEFAULT_MODE")
	if raw := os.Getenv("WMC_RUNNER_ENABLED"); raw != "" {
		enabled, err := strconv.ParseBool(raw)
		if err != nil {
			return "", errors.New("invalid WMC_RUNNER_ENABLED")
		}
		if !enabled {
			return "", nil
		}
		if mode == "" {
			mode = "serve"
		}
	}
	switch mode {
	case "", "serve", "record-many":
		return mode, nil
	default:
		return "", errors.New("WMC_DEFAULT_MODE must be serve or record-many")
	}
}

// Apply defaults through the flag validators after parsing. In particular an
// explicit --config replaces a directory from the environment and vice versa.
func runnerDefaults(fs *flag.FlagSet, prefix string, names ...string) error {
	var sections []string
	if prefix != "WMC_" {
		sections = []string{strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(prefix, "WMC_"), "_"))}
	}
	return commandDefaults(fs, sections, prefix, names...)
}

// Only apply defaults for the options explicitly supported by the command.
func nestedDefaults(fs *flag.FlagSet, group, action string, names ...string) error {
	group = strings.ReplaceAll(group, "-", "_")
	action = strings.ReplaceAll(action, "-", "_")
	prefix := "WMC_" + strings.ToUpper(group+"_"+action) + "_"
	return commandDefaults(fs, []string{group, action}, prefix, names...)
}

func commandDefaults(fs *flag.FlagSet, sections []string, prefix string, names ...string) error {
	set := map[string]bool{}
	mark := func(name string) {
		set[name] = true
		switch name {
		case "q", "v":
			set["request-log-level"] = true
		case "p":
			if fs.Lookup("profile") != nil {
				set["profile"] = true
			} else {
				set["reverse-proxy-port"] = true
			}
		case "port":
			set["reverse-proxy-port"] = true
		case "o":
			if fs.Lookup("output") != nil {
				set["output"] = true
			} else {
				set["hostname"] = true
			}
		case "f":
			set["file"] = true
		case "t":
			set["type"] = true
		case "w":
			set["watch"] = true
		case "c", "cert", "client-certificate":
			set["client-certificate"] = true
			set["client-certificate-store"] = true
			set["client-certificate-store-password"] = true
			set["client-certificate-store-alias"] = true
		case "client-certificate-store":
			set["client-certificate"] = true
		case "batch-size":
			set["max-batch-requests"] = true
		case "config":
			set["wiremock-dir"] = true
		case "wiremock-dir":
			set["config"] = true
		}
	}
	fs.Visit(func(f *flag.Flag) { mark(f.Name) })
	var env []string
	for _, name := range names {
		if set[name] {
			continue
		}
		key := prefix + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		if value := os.Getenv(key); value != "" {
			env = append(env, name)
			if err := fs.Set(name, value); err != nil {
				return fmt.Errorf("invalid %s: %w", key, err)
			}
		}
	}
	if len(sections) == 0 {
		return nil
	}
	// Mask mutually exclusive alternatives from the lower-priority source
	// only after applying all defaults from this source.
	for _, name := range env {
		mark(name)
	}
	fields, err := commandValues(sections...)
	if err != nil {
		return err
	}
	for _, name := range names {
		if set[name] {
			continue
		}
		key := strings.ReplaceAll(name, "-", "_")
		node, ok := fields[key]
		if !ok {
			continue
		}
		switch node.ShortTag() {
		case "!!str", "!!int", "!!bool", "!!float":
			if fs.Set(name, node.Value) == nil {
				continue
			}
		}
		return fmt.Errorf("invalid value for %s.%s in WMC_VALUES_CONFIG_FILE", strings.Join(sections, "."), key)
	}
	return nil
}
