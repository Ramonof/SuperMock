package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"SuperStub/internal/runnerext"
	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/services/rest"
)

type playbackConfig struct {
	disableHTTP2Plain, disableHTTP2TLS bool
	loggedResponseLimit                *int
	chunked                            string
	disableGzip                        bool
	journalEntries                     int
	proxyOrigins                       runnerproxy.Origins
	webhookOrigins                     runnerproxy.Origins
	coreJar                            string
	requestLogLevel                    string
	manifest                           string
	tlsCertOut                         string
	profile                            string
	adminPort                          int
	watch                              bool
}

func parsePlayback(args []string, stderr io.Writer) (playbackConfig, error) {
	return playbackFlags(args, stderr, false)
}

func playbackFlags(args []string, stderr io.Writer, serve bool) (playbackConfig, error) {
	var cfg playbackConfig
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)
	requestLogFlags(fs, &cfg.requestLogLevel)
	fs.StringVar(&cfg.chunked, "use-chunked-encoding", "always", "HTTP/1.1 transfer policy: always, never, or body_file")
	fs.BoolVar(&cfg.disableHTTP2Plain, "disable-http2-plain", false, "disable cleartext HTTP/2 for playback services")
	fs.BoolVar(&cfg.disableHTTP2TLS, "disable-http2-tls", false, "disable HTTP/2 over TLS for playback services")
	fs.BoolVar(&cfg.disableGzip, "disable-gzip", false, "disable gzip compression of HTTP responses")
	fs.StringVar(&cfg.tlsCertOut, "tls-cert-out", "", "write the generated public localhost certificate to a new PEM file")
	fs.BoolVar(&cfg.watch, "watch", false, "reload changed mapping files while serving")
	fs.BoolVar(&cfg.watch, "w", false, "short form of --watch")
	fs.Func("allow-proxy-origin", "allow stub proxy requests to this HTTP(S) origin (repeatable)", cfg.proxyOrigins.Add)
	fs.Func("allow-webhook-origin", "allow asynchronous webhooks to this HTTP(S) origin (repeatable)", func(raw string) error {
		if err := cfg.webhookOrigins.Add(raw); err != nil {
			return errors.New("expected an HTTP(S) webhook origin without a path, query, credentials or fragment")
		}
		return nil
	})
	defaultPort := 0
	if serve {
		defaultPort = -1
		fs.IntVar(&cfg.journalEntries, "max-request-journal-entries", 0, "keep up to 1–1000 recent requests in memory per service for trusted Java extensions (0 disables)")
		fs.Func("logged-response-body-size-limit", "limit the logged response body in Java serve events to this many bytes", func(value string) error {
			n, err := strconv.ParseInt(value, 10, 32)
			if err != nil || n < 0 {
				return errors.New("expected a nonnegative byte limit up to 2147483647")
			}
			size := int(n)
			cfg.loggedResponseLimit = &size
			return nil
		})
		fs.Func("wiremock-jar", "use WireMock Standalone with trusted JARs from extensions/ for HTTP services", func(value string) error {
			if strings.TrimSpace(value) == "" || cfg.coreJar != "" {
				return errors.New("expected one WireMock Standalone JAR path")
			}
			cfg.coreJar = value
			return nil
		})
	}
	fs.IntVar(&cfg.adminPort, "admin-port", defaultPort, "loopback reload endpoint (-1 selects a free port, 0 disables)")
	dir := fs.String("wiremock-dir", ".wiremock", "directory containing wiremock.yaml")
	fs.StringVar(&cfg.manifest, "config", "", "explicit service manifest")
	profileFlags(fs, &cfg.profile)
	if err := fs.Parse(args); err != nil {
		return cfg, err
	}
	if err := runnerDefaults(fs, "WMC_RUN_", "request-log-level", "wiremock-dir", "config", "profile", "watch", "disable-gzip", "use-chunked-encoding", "disable-http2-plain", "disable-http2-tls"); err != nil {
		return cfg, err
	}
	if serve {
		if err := runnerDefaults(fs, "WMC_", "admin-port"); err != nil {
			return cfg, err
		}
	}
	if cfg.loggedResponseLimit != nil && cfg.coreJar == "" {
		return cfg, errors.New("--logged-response-body-size-limit requires --wiremock-jar")
	}
	if cfg.journalEntries < 0 || cfg.journalEntries > 1000 || cfg.journalEntries > 0 && cfg.coreJar == "" {
		return cfg, errors.New("expected --max-request-journal-entries 1..1000 with --wiremock-jar or 0 to disable")
	}
	switch cfg.chunked {
	case "always", "never", "body_file":
	default:
		return cfg, errors.New("expected --use-chunked-encoding always, never, or body_file")
	}
	if cfg.adminPort < -1 || cfg.adminPort > 65535 {
		return cfg, errors.New("invalid admin port")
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
	return runPlaybackMode(ctx, args, stdout, stderr, false)
}

func runPlaybackMode(ctx context.Context, args []string, stdout, stderr io.Writer, serve bool) error {
	cfg, err := playbackFlags(args, stderr, serve)
	if err != nil {
		return err
	}
	plan, err := preparePlayback(cfg, stderr)
	if err != nil {
		return err
	}
	if cfg.adminPort != 0 {
		plan.services = append(plan.services, options{name: "Runner admin", port: cfg.adminPort, playback: plan.group})
	}
	return plan.run(ctx, stdout, stderr, nil, nil)
}

func preparePlayback(cfg playbackConfig, stderr io.Writer) (*runnerPlan, error) {
	manifest, err := loadRecorderManifest(cfg.manifest, cfg.profile)
	if err != nil {
		return nil, err
	}
	var extensions *runnerext.Config
	if cfg.coreJar != "" {
		extensions, err = runnerext.Discover(cfg.coreJar, filepath.Join(filepath.Dir(cfg.manifest), "extensions"))
		if err != nil {
			return nil, err
		}
		extensions.JournalEntries = cfg.journalEntries
		extensions.LoggedResponseLimit = cfg.loggedResponseLimit
	}
	logger := log.New(stderr, "", 0)
	sources, err := loadPlaybackSources(cfg.manifest, manifest.DataSources, logger)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(manifest.Services))
	for key := range manifest.Services {
		names = append(names, key)
	}
	sort.Strings(names)
	services := make([]options, 0, len(names)+1)
	group := playbackGroup{catalog: sources, logger: logger, extensions: extensions, webhooks: rest.NewPlaybackWebhooks(cfg.webhookOrigins)}
	for _, key := range names {
		svc := manifest.Services[key]
		opt, err := playbackOptions(cfg.manifest, key, svc)
		if err != nil {
			return nil, fmt.Errorf("service %q: %w", key, err)
		}
		instance := &playbackService{proxyOrigins: cfg.proxyOrigins, webhooks: group.webhooks, rpc: opt.grpcPlayback, config: cfg.manifest, key: key, path: svc.Path, name: opt.name, allowMissing: cfg.watch, catalog: sources, logger: logger}
		instance.disableGzip = cfg.disableGzip
		instance.chunked = cfg.chunked
		instance.graphQL = strings.EqualFold(svc.Type, "graphql")
		if svc.OpenAPI != nil && svc.OpenAPI.ValidationMode != nil {
			instance.validationMode = *svc.OpenAPI.ValidationMode
		}
		instance.useExtensions = extensions != nil && opt.grpcPlayback == nil
		if _, err := instance.reload(); err != nil {
			return nil, fmt.Errorf("service %q: %w", key, err)
		}
		group.services = append(group.services, instance)
		if opt.grpcPlayback == nil {
			opt.playback = instance
			opt.playbackProtocols = new(http.Protocols)
			opt.playbackProtocols.SetHTTP1(true)
			opt.playbackProtocols.SetHTTP2(!cfg.disableHTTP2TLS)
			opt.playbackProtocols.SetUnencryptedHTTP2(!cfg.disableHTTP2Plain)
		}
		opt.tlsCertOut = cfg.tlsCertOut
		opt.requestLog.level = cfg.requestLogLevel
		services = append(services, opt)
	}
	return &runnerPlan{services: services, group: &group, watch: cfg.watch}, nil
}

func playbackOptions(config, key string, s recorderService) (options, error) {
	var opt options
	switch strings.ToLower(s.Type) {
	case "grpc":
		if s.Descriptor != "" {
			return opt, errors.New("local gRPC playback expects grpc.dsc in the service directory")
		}
		opt.grpcPlayback = new(localGRPC)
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
		if s.HTTPS.Port < -1 || s.HTTPS.Port == 0 || s.HTTPS.Port > 65535 {
			return opt, errors.New("https requires port 1-65535 or -1 for a free port")
		}
		if err := opt.configureHTTPS(config, s.HTTPS); err != nil {
			return opt, err
		}
	}
	return opt, nil
}
