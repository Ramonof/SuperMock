package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"SuperStub/internal/services/rest"
	"SuperStub/internal/tlsstore"
)

func parseServices(args []string, stderr io.Writer) ([]options, error) {
	if len(args) == 0 || args[0] != "many" && args[0] != "record-many" {
		o, err := parseOptions(args, stderr)
		return []options{o}, err
	}
	flags := flag.NewFlagSet("record many", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var adminPort int
	var level, clientPEM string
	clientCertificateFlags(flags, &clientPEM, false)
	store := clientStoreFlags(flags)
	requestLogFlags(flags, &level)
	certOut := flags.String("tls-cert-out", "", "write the generated public localhost certificate to a new PEM file")
	defaultConfig := "record.yaml"
	if args[0] == "record-many" {
		defaultConfig = filepath.Join(".wiremock", "wiremock.yaml")
		flags.IntVar(&adminPort, "admin-port", 0, "loopback flush endpoint (-1 selects a free port, 0 disables)")
	}
	config := flags.String("config", defaultConfig, "YAML file with service targets, ports and destinations")
	directory := flags.String("wiremock-dir", "", "directory containing wiremock.yaml")
	local := flags.Bool("local", false, "record HTTP services into local stub-mappings.yaml bundles instead of project or out destinations")
	var profile string
	profileFlags(flags, &profile)
	var limits batchLimits
	limits.flags(flags)
	var policy duplicatePolicy
	var rules *rest.RecordingRules
	importConfigFlag(flags, &policy, &rules)
	var selected map[string]bool
	flags.Func("include-services", "comma-separated service names to record; other services still forward traffic", func(value string) error {
		if selected == nil {
			selected = make(map[string]bool)
		}
		for _, item := range strings.Split(value, ",") {
			name := strings.TrimSpace(item)
			if name == "" {
				return errors.New("empty service name")
			}
			selected[name] = true
		}
		return nil
	})
	if err := flags.Parse(args[1:]); err != nil {
		return nil, err
	}
	if args[0] == "record-many" {
		if err := runnerDefaults(flags, "WMC_", "admin-port"); err != nil {
			return nil, err
		}
		if adminPort < -1 || adminPort > 65535 {
			return nil, errors.New("invalid admin port")
		}
		if err := runnerDefaults(flags, "WMC_RECORD_MANY_", "client-certificate", "client-certificate-store", "client-certificate-store-password", "client-certificate-store-alias", "request-log-level", "wiremock-dir", "config", "local", "profile", "include-services", "max-batch-bytes", "max-batch-requests", "import-config-file"); err != nil {
			return nil, err
		}
	}
	if err := store.validate(clientPEM, ""); err != nil {
		return nil, err
	}
	if flags.NArg() != 0 {
		return nil, errors.New("unexpected record many arguments")
	}
	var explicitConfig, explicitDir bool
	flags.Visit(func(f *flag.Flag) {
		explicitConfig = explicitConfig || f.Name == "config"
		explicitDir = explicitDir || f.Name == "wiremock-dir"
	})
	if explicitDir {
		if explicitConfig || *directory == "" {
			return nil, errors.New("choose --config or a nonempty --wiremock-dir")
		}
		*config = filepath.Join(*directory, "wiremock.yaml")
	}
	manifest, err := loadRecorderManifest(*config, profile)
	if err != nil {
		return nil, err
	}
	for name := range selected {
		if _, ok := manifest.Services[name]; !ok {
			return nil, fmt.Errorf("unknown recording service %q", name)
		}
	}
	names := make([]string, 0, len(manifest.Services))
	for name := range manifest.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	resolve := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(filepath.Dir(*config), path)
	}
	var services []options
	var clientCert *tls.Certificate
	ports := make(map[int]string)
	bundles := make(map[string]string)
	for _, name := range names {
		if strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, errors.New("invalid recording service name")
		}
		s := manifest.Services[name]
		o := options{adminPort: adminPort, name: name, port: s.Port, project: s.Project, directory: resolve(s.Out), target: rest.LocalRecordingTarget{URL: s.Target, CertFile: resolve(s.Cert), KeyFile: resolve(s.Key), CAFile: resolve(s.CA)}}
		// A service-specific pair stays together. Never reuse credentials on plaintext targets.
		if s.Cert == "" && s.Key == "" && strings.HasPrefix(strings.ToLower(s.Target), "https://") {
			if store.file != "" && clientCert == nil {
				clientCert, err = store.load()
				if err != nil {
					return nil, fmt.Errorf("load shared client certificate: %w", err)
				}
			}
			o.target.ClientCertificate = clientCert
			o.target.CertFile = clientPEM
		}
		o.forwardOnly = selected != nil && !selected[name]
		switch strings.ToLower(s.Type) {
		case "grpc":
			if (s.Descriptor == "") == (s.Path == "") {
				return nil, fmt.Errorf("service %s: provide a descriptor file or a path containing grpc.dsc", name)
			}
			o.descriptor = resolve(s.Descriptor)
			if s.Path != "" {
				o.descriptor = filepath.Join(resolve(s.Path), "grpc.dsc")
			}
		case "", "http", "rest", "graphql", "unstructured":
			if s.Descriptor != "" {
				return nil, fmt.Errorf("service %s: descriptor requires type gRPC", name)
			}
		default:
			return nil, fmt.Errorf("service %s: unknown type %q", name, s.Type)
		}
		if s.HTTPS != nil {
			if o.descriptor != "" || s.HTTPS.Port < -1 || s.HTTPS.Port > 65535 || s.HTTPS.Port == 0 && s.HTTPS.Certificate == nil {
				return nil, fmt.Errorf("service %s: https requires HTTP and a valid port", name)
			}
			if err := o.configureHTTPS(*config, s.HTTPS); err != nil {
				return nil, fmt.Errorf("service %s: %w", name, err)
			}
		}
		if *local && !o.forwardOnly {
			if o.descriptor != "" {
				return nil, fmt.Errorf("service %s: --local requires HTTP mappings, not gRPC", name)
			}
			dir, e := pullDirectory(*config, name, s.Path)
			if e != nil {
				return nil, fmt.Errorf("service %s: %w", name, e)
			}
			normalized := strings.ToLower(filepath.Clean(dir))
			if other, exists := bundles[normalized]; exists {
				return nil, fmt.Errorf("services %s and %s share a local recording directory", other, name)
			}
			bundles[normalized] = name
			o.project, o.directory, o.bundle = 0, dir, true
			if s.Path == "" {
				o.backfill = &localServiceRef{config: *config, key: name}
			}
		}
		o.tlsCertOut = *certOut
		o.requestLog.level = level
		o.batchLimits = limits
		o.policy = policy
		if !o.forwardOnly {
			if rules != nil && o.descriptor != "" {
				return nil, fmt.Errorf("service %s: HTTP transformations do not support gRPC", name)
			}
			o.target.Rules = rules
		}
		rewrite := manifest.Global.RewriteOriginHostname
		if s.RewriteOriginHostname != nil {
			rewrite = *s.RewriteOriginHostname
		}
		o.target.NoRewriteOriginHostname = !rewrite
		if o.port == -1 {
			o.port = 0
		}
		if o.project > 0 {
			o.api = manifest.API
		}
		if err := o.validate(); err != nil {
			return nil, fmt.Errorf("service %s: %w", name, err)
		}
		for _, port := range []int{o.port, o.httpsPort} {
			if port == 0 {
				continue
			}
			if other, ok := ports[port]; ok {
				return nil, fmt.Errorf("services %s and %s both use port %d", other, name, port)
			}
			ports[port] = name
		}
		services = append(services, o)
	}
	// Reserve requested ports before asking the OS to allocate dynamic ones.
	sort.SliceStable(services, func(i, j int) bool { return services[i].port != 0 && services[j].port == 0 })
	return services, nil
}

type recorderServer struct {
	serve func(context.Context, net.Listener) error
	close func() error
	flush func(context.Context) error
}

func (o options) prepare(stderr io.Writer) (recorderServer, error) {
	if o.requestLog.enabled() && o.requestLog.output == nil {
		o.requestLog.output = log.New(stderr, "", 0)
	}
	if o.grpcPlayback != nil {
		return recorderServer{serve: grpcListener(o.loggedRPC(o.grpcPlayback.handle))}, nil
	}
	if o.playback != nil {
		return serviceHandler(o.loggedHTTP(o.playback), nil, o.playbackProtocols), nil
	}
	if o.descriptor != "" {
		return o.grpcRecorder(stderr)
	}
	handler, flush, err := o.handler(stderr)
	if err != nil {
		return recorderServer{}, err
	}
	return serviceHandler(o.loggedHTTP(handler), flush, nil), nil
}

func serviceHandler(handler http.Handler, flush func(context.Context) error, protocols *http.Protocols) recorderServer {
	return recorderServer{serve: func(ctx context.Context, l net.Listener) error {
		return serveWithProtocols(ctx, l, handler, protocols)
	}, flush: flush}
}

func run(ctx context.Context, services []options, stdout, stderr io.Writer) error {
	return runBound(ctx, services, stdout, stderr, nil, nil)
}

func runBound(ctx context.Context, services []options, stdout, stderr io.Writer, control *recordingAdmin, ready func()) error {
	type endpoint struct {
		label     string
		listener  net.Listener
		port      int
		tlsConfig *tls.Config
		scheme    string
		recorderServer
	}
	if len(services) > 0 && services[0].adminPort != 0 {
		control = &recordingAdmin{}
		services = append(services[:len(services):len(services)], options{name: "Runner admin", port: services[0].adminPort, playback: control})
	}
	endpoints := make([]endpoint, 0, len(services))
	requestLogger := log.New(stderr, "", 0)
	var generated *tls.Certificate
	for _, o := range services {
		var cfg *tls.Config
		if o.autoTLS {
			if generated == nil {
				cert, err := loopbackCertificate()
				if err != nil {
					return fmt.Errorf("generate loopback certificate: %w", err)
				}
				generated = &cert
			}
			cfg = &tls.Config{Certificates: []tls.Certificate{*generated}, MinVersion: tls.VersionTLS12}
		} else if o.serverPEM != "" || o.serverStore != nil {
			var cert tls.Certificate
			var err error
			if store := o.serverStore; store != nil {
				var password string
				if store.Password != nil {
					password = *store.Password
				}
				cert, err = tlsstore.Load(store.KeyStore, password, store.Alias)
			} else {
				cert, err = tls.LoadX509KeyPair(o.serverPEM, o.serverPEM)
			}
			if err != nil {
				return fmt.Errorf("load HTTPS certificate for %s: %w", o.name, err)
			}
			cfg = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		}
		o.control = control
		o.requestLog.output = requestLogger
		server, err := o.prepare(stderr)
		if err != nil {
			return fmt.Errorf("prepare service %q: %w", o.name, err)
		}
		if server.close != nil {
			defer server.close()
		}
		label := "Recording"
		if o.playback != nil || o.grpcPlayback != nil {
			label = "Serving"
		}
		if o.forwardOnly {
			label = "Forwarding"
		}
		if o.name != "" {
			label += " " + o.name
		}
		scheme := "http"
		if o.descriptor != "" || o.grpcPlayback != nil {
			scheme = "grpc"
		}
		if cfg != nil {
			secureScheme := "https"
			if o.grpcPlayback != nil {
				secureScheme = "grpcs"
				cfg.NextProtos = []string{"h2"}
			} else if protocols := o.playbackProtocols; protocols != nil {
				// The listener wraps TLS before http.Server.Serve, so ALPN must be
				// configured here instead of relying on ServeTLS to set it up.
				cfg.NextProtos = []string{"http/1.1"}
				if protocols.HTTP2() {
					cfg.NextProtos = []string{"h2", "http/1.1"}
				}
			}
			endpoints = append(endpoints, endpoint{label: label, scheme: secureScheme, port: o.httpsPort, tlsConfig: cfg, recorderServer: server})
			// No plaintext fallback unless a separate fixed port was requested.
			if o.port == 0 {
				continue
			}
			server.flush = nil // Both listeners share the same batch.
		}
		endpoints = append(endpoints, endpoint{label: label, scheme: scheme, port: max(0, o.port), recorderServer: server})
	}
	// Reserve fixed HTTP and HTTPS ports before assigning any dynamic ports.
	sort.SliceStable(endpoints, func(i, j int) bool { return endpoints[i].port != 0 && endpoints[j].port == 0 })
	for i := range endpoints {
		e := &endpoints[i]
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(e.port)))
		if err != nil {
			return fmt.Errorf("bind service %q: %w", e.label, err)
		}
		defer listener.Close()
		e.listener = listener
		if e.tlsConfig != nil {
			e.listener = tls.NewListener(listener, e.tlsConfig)
		}
	}
	if len(services) > 0 && services[0].tlsCertOut != "" {
		if err := saveLoopbackCertificate(services[0].tlsCertOut, generated); err != nil {
			return fmt.Errorf("export public certificate: %w", err)
		}
	}
	group, stop := context.WithCancel(ctx)
	defer stop()
	done := make(chan error, len(endpoints))
	for _, e := range endpoints {
		go func() { done <- e.serve(group, e.listener) }()
	}
	for _, e := range endpoints {
		fmt.Fprintf(stdout, "%s at %s://%s\n", e.label, e.scheme, e.listener.Addr())
	}
	if ready != nil {
		ready()
	}
	var result error
	for range endpoints {
		err := <-done
		if err != nil && result == nil {
			result = err
		}
		stop()
	}
	for _, e := range endpoints {
		if e.flush != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			err := e.flush(ctx)
			cancel()
			if err != nil {
				result = errors.Join(result, fmt.Errorf("%s: flush pending recordings: %w", e.label, err))
			}
		}
	}
	return result
}
