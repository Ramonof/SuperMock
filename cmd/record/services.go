package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"SuperStub/internal/services/rest"
	"gopkg.in/yaml.v3"
)

type recorderManifest struct {
	Global struct {
		RewriteOriginHostname bool `yaml:"rewriteOriginHostname"`
	} `yaml:"global"`
	API      string `yaml:"api"`
	Services map[string]struct {
		Target                string `yaml:"target"`
		Type                  string `yaml:"type"`
		Descriptor            string `yaml:"descriptor"`
		Path                  string `yaml:"path"`
		Port                  int    `yaml:"port"`
		Project               int    `yaml:"project"`
		Out                   string `yaml:"out"`
		Cert                  string `yaml:"cert"`
		Key                   string `yaml:"key"`
		CA                    string `yaml:"ca"`
		RewriteOriginHostname *bool  `yaml:"rewriteOriginHostname"`
	} `yaml:"services"`
}

func parseServices(args []string, stderr io.Writer) ([]options, error) {
	if len(args) == 0 || args[0] != "many" {
		o, err := parseOptions(args, stderr)
		return []options{o}, err
	}
	flags := flag.NewFlagSet("record many", flag.ContinueOnError)
	flags.SetOutput(stderr)
	config := flags.String("config", "record.yaml", "YAML file with service targets, ports and destinations")
	var limits batchLimits
	limits.flags(flags)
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
	if flags.NArg() != 0 {
		return nil, errors.New("unexpected record many arguments")
	}
	file, err := os.Open(*config)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := yaml.NewDecoder(file)
	decoder.KnownFields(true)
	var manifest recorderManifest
	manifest.Global.RewriteOriginHostname = true
	if err := decoder.Decode(&manifest); err != nil {
		return nil, err
	}
	if decoder.Decode(new(any)) != io.EOF || len(manifest.Services) == 0 {
		return nil, errors.New("expected one document with named recording services")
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
	ports := make(map[int]string)
	for _, name := range names {
		if strings.TrimSpace(name) == "" || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return nil, errors.New("invalid recording service name")
		}
		s := manifest.Services[name]
		o := options{name: name, port: s.Port, project: s.Project, directory: resolve(s.Out), target: rest.LocalRecordingTarget{URL: s.Target, CertFile: resolve(s.Cert), KeyFile: resolve(s.Key), CAFile: resolve(s.CA)}}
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
			if s.Descriptor != "" || s.Path != "" {
				return nil, fmt.Errorf("service %s: descriptor and path require type gRPC", name)
			}
		default:
			return nil, fmt.Errorf("service %s: unknown type %q", name, s.Type)
		}
		o.batchLimits = limits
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
		if o.port != 0 {
			if other, ok := ports[o.port]; ok {
				return nil, fmt.Errorf("services %s and %s both use port %d", other, name, o.port)
			}
			ports[o.port] = name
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
	if o.descriptor != "" {
		return o.grpcRecorder(stderr)
	}
	handler, flush, err := o.handler(stderr)
	return recorderServer{serve: func(ctx context.Context, l net.Listener) error {
		return serveRecorder(ctx, l, handler)
	}, flush: flush}, err
}

func run(ctx context.Context, services []options, stdout, stderr io.Writer) error {
	type endpoint struct {
		label    string
		listener net.Listener
		scheme   string
		recorderServer
	}
	endpoints := make([]endpoint, 0, len(services))
	for _, o := range services {
		server, err := o.prepare(stderr)
		if err != nil {
			return fmt.Errorf("prepare recorder %q: %w", o.name, err)
		}
		if server.close != nil {
			defer server.close()
		}
		listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.port)))
		if err != nil {
			return fmt.Errorf("bind recorder %q: %w", o.name, err)
		}
		defer listener.Close()
		label := "Recording"
		if o.forwardOnly {
			label = "Forwarding"
		}
		if o.name != "" {
			label += " " + o.name
		}
		scheme := "http"
		if o.descriptor != "" {
			scheme = "grpc"
		}
		endpoints = append(endpoints, endpoint{label, listener, scheme, server})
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
