package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"SuperStub/internal/services/rest"
)

type playbackConfig struct {
	manifest string
	profile  string
}

func parsePlayback(args []string, stderr io.Writer) (playbackConfig, error) {
	var cfg playbackConfig
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("wiremock-dir", ".wiremock", "directory containing wiremock.yaml")
	fs.StringVar(&cfg.manifest, "config", "", "explicit service manifest")
	fs.StringVar(&cfg.profile, "profile", "", "named sibling profile")
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	var configSet, dirSet bool
	fs.Visit(func(f *flag.Flag) {
		configSet = configSet || f.Name == "config"
		dirSet = dirSet || f.Name == "wiremock-dir"
	})
	if fs.NArg() != 0 || configSet && dirSet || configSet && cfg.manifest == "" || *dir == "" {
		return cfg, errors.New("expected --config FILE or --wiremock-dir DIRECTORY")
	}
	if !configSet {
		cfg.manifest = filepath.Join(*dir, "wiremock.yaml")
	}
	return cfg, nil
}

func runPlayback(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	cfg, err := parsePlayback(args, stderr)
	if err != nil {
		return err
	}
	manifest, err := loadRecorderManifest(cfg.manifest, cfg.profile)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(manifest.Services))
	for key := range manifest.Services {
		names = append(names, key)
	}
	sort.Strings(names)
	services := make([]options, 0, len(names))
	for _, key := range names {
		svc := manifest.Services[key]
		opt, err := playbackOptions(cfg.manifest, key, svc)
		if err != nil {
			return fmt.Errorf("service %q: %w", key, err)
		}
		services = append(services, opt)
	}
	return run(ctx, services, stdout, stderr)
}

func playbackOptions(config, key string, s recorderService) (options, error) {
	var opt options
	switch strings.ToLower(s.Type) {
	case "", "rest", "http", "graphql", "unstructured":
	default:
		return opt, fmt.Errorf("unsupported local service type %q", s.Type)
	}
	opt.name = key
	if s.Name != "" {
		opt.name = s.Name
	}
	if strings.TrimSpace(key) == "" || strings.TrimSpace(opt.name) == "" || strings.IndexFunc(key+opt.name, unicode.IsControl) >= 0 {
		return opt, errors.New("invalid service name")
	}
	if s.Port < -1 || s.Port > 65535 || s.Port == 0 && s.HTTPS == nil {
		return opt, errors.New("expected port 1-65535, -1 for a free port, or https")
	}
	opt.port = s.Port
	if s.HTTPS != nil {
		if s.HTTPS.Port < -1 || s.HTTPS.Port == 0 || s.HTTPS.Port > 65535 || strings.TrimSpace(s.HTTPS.Certificate.PEM) == "" {
			return opt, errors.New("https requires port and certificate.pem")
		}
		opt.httpsPort = max(0, s.HTTPS.Port)
		opt.serverPEM = s.HTTPS.Certificate.PEM
		if !filepath.IsAbs(opt.serverPEM) {
			opt.serverPEM = filepath.Join(filepath.Dir(config), opt.serverPEM)
		}
	}
	handler, err := loadPlayback(config, key, s.Path)
	if err != nil {
		return opt, err
	}
	opt.playback = handler
	return opt, nil
}

func loadPlayback(config, key, path string) (http.Handler, error) {
	dir, err := pullDirectory(config, key, path)
	if err != nil {
		return nil, err
	}
	data, err := readMappingBundle(dir, true)
	if err != nil {
		return nil, err
	}
	return rest.NewPlayback(data)
}
