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
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		set[f.Name] = true
		switch f.Name {
		case "q", "v":
			set["request-log-level"] = true
		case "p":
			set["profile"] = true
		case "w":
			set["watch"] = true
		case "c", "client-certificate":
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
	})
	for _, name := range names {
		if set[name] {
			continue
		}
		key := prefix + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		if value := os.Getenv(key); value != "" {
			if err := fs.Set(name, value); err != nil {
				return fmt.Errorf("invalid %s: %w", key, err)
			}
		}
	}
	return nil
}
