package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// Resolve a CLI destination without consulting the manifest's administrative
// endpoint. A service's YAML must not change where SUPERMOCK_TOKEN is sent.
func (o *options) recordingDestination(to, config, wiremockDir string) error {
	if to == "" {
		if config != "" || wiremockDir != "" {
			return errors.New("--config and --wiremock-dir require --to=local:SERVICE")
		}
		return nil
	}
	kind, id, ok := strings.Cut(to, ":")
	if to != "local" && (!ok || id == "") {
		return errors.New("expected --to=local:SERVICE or --to=cloud:PROJECT")
	}
	switch kind {
	case "cloud":
		if config != "" || wiremockDir != "" {
			return errors.New("use --api to select a SuperMock server for cloud:PROJECT")
		}
		project, err := localProjectID(id)
		if err != nil {
			return errors.New("expected a positive SuperMock project ID")
		}
		o.project = project
	case "local":
		if o.api != "" {
			return errors.New("--api cannot be combined with a local service")
		}
		if config != "" && wiremockDir != "" {
			return errors.New("choose --config or --wiremock-dir")
		}
		if config == "" {
			if wiremockDir == "" {
				wiremockDir = ".wiremock"
			}
			config = filepath.Join(wiremockDir, "wiremock.yaml")
		}
		if to == "local" {
			o.interactive = &interactiveRecording{config: config, policy: o.policy}
			o.bundle = true
			return nil
		}
		manifest, err := loadRecorderManifest(config, "")
		if err != nil {
			return err
		}
		service, ok := manifest.Services[id]
		if !ok {
			return fmt.Errorf("unknown local service %q", id)
		}
		switch strings.ToLower(service.Type) {
		case "", "rest", "http", "graphql", "unstructured":
		default:
			return fmt.Errorf("local HTTP recording does not support service type %q", service.Type)
		}
		dir, err := pullDirectory(config, id, service.Path)
		if err != nil {
			return err
		}
		o.directory, o.bundle = dir, true
		if service.Path == "" {
			o.backfill = &localServiceRef{config: config, key: id, assignPort: true}
		}
	default:
		return errors.New("expected --to=local:SERVICE or --to=cloud:PROJECT")
	}
	return nil
}
