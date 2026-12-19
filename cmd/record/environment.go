package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"SuperStub/internal/domain/models"
	"gopkg.in/yaml.v3"
)

func createEnvironment(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New("use environments create --profile NAME [--config record.yaml]")
	}
	flags := flag.NewFlagSet("environments create", flag.ContinueOnError)
	flags.SetOutput(stderr)
	config := flags.String("config", "record.yaml", "base service manifest")
	profile := flags.String("profile", "", "new environment name")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if !models.ValidProfileName(*profile) || flags.NArg() != 0 {
		return errors.New("expected --profile NAME")
	}
	path := profilePath(*config, *profile)
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("profile already exists: %s", path)
	}
	manifest, err := loadRecorderManifest(*config, "")
	if err != nil {
		return err
	}
	req := models.EnvironmentRequest{Profile: *profile, Services: make(map[string]string)}
	for key, service := range manifest.Services {
		switch strings.ToLower(service.Type) {
		case "", "http", "rest", "graphql", "unstructured", "grpc":
		default:
			return fmt.Errorf("service %q: unknown type %q", key, service.Type)
		}
		name := service.Name
		if name == "" {
			name = key
		}
		req.Services[key] = name
	}
	if _, err := req.ProjectNames(); err != nil {
		return err
	}
	admin, err := newAdminClient(manifest.API)
	if err != nil {
		return err
	}
	// Verify the directory is writable before asking the server to create projects.
	f, err := os.CreateTemp(filepath.Dir(path), ".environment-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	result, err := admin.createProjects(ctx, req)
	if err != nil {
		return err
	}
	data, err := yaml.Marshal(result)
	if err != nil {
		return err
	}
	if err := publishProfile(f, path, data); err != nil {
		// The server already committed. Provide the non-secret mapping for
		// recovery without issuing another request or replacing a user's file.
		fmt.Fprintf(stderr, "Projects created. Save this profile manually:\n%s", data)
		return err
	}
	fmt.Fprintf(stdout, "Created %s with %d projects\n", path, len(result.Services))
	return nil
}

func publishProfile(f *os.File, path string, data []byte) error {
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Link(f.Name(), path)
}

func (c *adminClient) createProjects(ctx context.Context, req models.EnvironmentRequest) (models.EnvironmentProfile, error) {
	var result models.EnvironmentProfile
	body, err := json.Marshal(req)
	if err != nil {
		return result, err
	}
	resp, err := c.post(ctx, "/environments", body)
	if err != nil {
		return result, fmt.Errorf("check environment projects before retrying: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		return result, errors.New("environment project name already exists")
	}
	if resp.StatusCode != http.StatusCreated {
		return result, fmt.Errorf("environment creation returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (256<<10)+1))
	invalid := errors.New("invalid environment response; check created projects before retrying")
	if err != nil || len(data) > 256<<10 || json.Unmarshal(data, &result) != nil || len(result.Services) != len(req.Services) {
		return result, invalid
	}
	seen := make(map[int]bool)
	for key := range req.Services {
		id := result.Services[key].Project
		if id <= 0 || seen[id] {
			return result, invalid
		}
		seen[id] = true
	}
	return result, nil
}
