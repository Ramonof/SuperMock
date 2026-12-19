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
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, name := range names {
		if set[name] || name == "request-log-level" && (set["v"] || set["q"]) || name == "watch" && set["w"] || name == "profile" && set["p"] ||
			name == "wiremock-dir" && set["config"] || name == "config" && set["wiremock-dir"] {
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
