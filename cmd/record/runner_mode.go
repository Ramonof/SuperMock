package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"

	"SuperStub/internal/runnerotel"
	"SuperStub/internal/services/rest"
)

// Serving notices and the three console exporters may write concurrently.
type runnerOutput struct {
	mu  sync.Mutex
	dst io.Writer
}

func (o *runnerOutput) Write(data []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.dst.Write(data)
}

type runnerPlan struct {
	services []options
	group    *playbackGroup
	watch    bool
}

func (p *runnerPlan) run(ctx context.Context, out, log io.Writer, control *recordingAdmin, ready func()) error {
	services := p.services
	if p.group != nil {
		defer p.group.webhooks.Close()
		out = &runnerOutput{dst: out}
		telemetry, err := runnerotel.New(ctx, out)
		if err != nil {
			return err
		}
		if telemetry != nil {
			defer func() {
				if telemetry.Shutdown() != nil {
					fmt.Fprintln(log, "Runner could not flush all OpenTelemetry signals")
				}
			}()
			// A failed mode switch can start this same plan again.
			services = append([]options(nil), p.services...)
			for i := range services {
				if _, ok := services[i].playback.(*playbackService); ok || services[i].grpcPlayback != nil {
					services[i].telemetry = telemetry
				}
			}
		}
	}
	if p.group != nil && p.group.extensions != nil {
		for _, service := range p.group.services {
			if !service.useExtensions {
				continue
			}
			snapshot := *service.current.Load()
			engine, err := p.group.extensions.Start(ctx, service.initial, rest.PlaybackOptions{
				FileTemplates: service.initialFiles, BodyFiles: snapshot.bodyFiles, Sources: service.catalog.byID, Missing: service.missingSource, ProxyOrigins: service.proxyOrigins, RateLimits: snapshot.limits.limits,
				Webhooks: service.webhooks, OpenAPI: snapshot.contract.validator, GraphQL: snapshot.schema.graphQL,
			})
			if err != nil {
				return fmt.Errorf("service %q: %w", service.name, err)
			}
			defer engine.Close()
			service.engine = engine
			service.initial = nil
			service.initialFiles = nil
			snapshot.handler = engine
			service.current.Store(&snapshot)
		}
	}
	if p.watch {
		watchCtx, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { defer close(done); p.group.watch(watchCtx) }()
		defer func() { cancel(); <-done }()
	}
	return runBound(ctx, services, out, log, control, ready)
}

type modeRequest struct {
	Mode   string            `json:"mode"`
	Config map[string]string `json:"config"`
}

func (m modeRequest) prepare(stderr io.Writer) (*runnerPlan, error) {
	recording := m.Mode == "record-many"
	if !recording && m.Mode != "serve" {
		return nil, errors.New("expected serve or record-many")
	}
	var args []string
	for key, value := range m.Config {
		switch key {
		case "profile":
		case "wiremock-dir":
			// Never let an HTTP caller select an arbitrary manifest containing
			// a third-party management URL or referencing local key files.
			prefix := "WMC_RUN_"
			if recording {
				prefix = "WMC_RECORD_MANY_"
			}
			defaults := flag.NewFlagSet("configured directory", flag.ContinueOnError)
			dir := defaults.String("wiremock-dir", ".wiremock", "")
			config := defaults.String("config", "", "")
			if err := runnerDefaults(defaults, prefix, "wiremock-dir", "config"); err != nil {
				return nil, err
			}
			want, err := filepath.Abs(*dir)
			got, e := filepath.Abs(value)
			if value == "" || err != nil || e != nil || want != got || *config != "" || *dir == "" {
				return nil, errors.New("unconfigured runner directory")
			}
		case "watch":
			if recording {
				return nil, errors.New("watch requires serve")
			}
		case "include-services", "max-batch-requests", "max-batch-bytes", "local":
			if !recording {
				return nil, errors.New("recording option requires record-many")
			}
		default:
			return nil, errors.New("unsupported mode option")
		}
		args = append(args, "--"+key+"="+value)
	}
	sort.Strings(args)
	if recording {
		services, err := parseServices(append([]string{"record-many", "--admin-port=0"}, args...), stderr)
		if err != nil {
			return nil, err
		}
		return &runnerPlan{services: services}, nil
	}
	cfg, err := playbackFlags(args, stderr, false)
	if err != nil {
		return nil, err
	}
	return preparePlayback(cfg, stderr)
}

type activeMode struct {
	plan   *runnerPlan
	admin  http.Handler
	cancel context.CancelFunc
	done   chan error
}

type runnerController struct {
	ctx      context.Context
	out, log io.Writer
	mu       sync.Mutex
	current  *activeMode
	failure  chan error
}

func (c *runnerController) start(plan *runnerPlan) error {
	ctx, cancel := context.WithCancel(c.ctx)
	a := &activeMode{plan: plan, cancel: cancel, done: make(chan error, 1)}
	var control *recordingAdmin
	if plan.group != nil {
		a.admin = plan.group
	} else {
		control = new(recordingAdmin)
		a.admin = control
	}
	ready := make(chan struct{})
	go func() {
		started := false
		err := plan.run(ctx, c.out, c.log, control, func() { started = true; close(ready) })
		if started && ctx.Err() == nil {
			select {
			case c.failure <- err:
			default:
			}
		}
		a.done <- err
	}()
	select {
	case <-ready:
		c.current = a
		return nil
	case err := <-a.done:
		cancel()
		return err
	}
}

func (c *runnerController) stop() error {
	a := c.current
	if a == nil {
		return nil
	}
	c.current = nil
	a.cancel()
	return <-a.done
}

func (c *runnerController) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !localAdminRequest(r) {
		http.Error(w, "local requests only", 403)
		return
	}
	if r.URL.Path != "/v1/mode" {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.current == nil {
			http.Error(w, "runner unavailable", 503)
			return
		}
		c.current.admin.ServeHTTP(w, r)
		return
	}
	if r.Method != "PUT" {
		w.Header().Set("Allow", "PUT")
		http.Error(w, "expected PUT", 405)
		return
	}
	if media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); media != "application/json" {
		http.Error(w, "expected JSON", 415)
		return
	}
	var change modeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&change) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid mode request", 400)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil || r.Context().Err() != nil || c.current == nil {
		http.Error(w, "runner unavailable", 503)
		return
	}
	old := c.current.plan
	pending := old.group == nil && change.Mode == "serve"
	next, err := change.prepare(c.log)
	if err != nil {
		http.Error(w, "invalid mode configuration", 400)
		return
	}
	err = c.stop()
	// Shutdown flush can update the same local bundles that will be served.
	if err == nil && pending {
		next, err = change.prepare(c.log)
	}
	if err == nil {
		err = c.start(next)
	}
	if err != nil {
		fmt.Fprintln(c.log, "Mode switch failed:", err)
		if rollback := c.start(old); rollback != nil {
			select {
			case c.failure <- rollback:
			default:
			}
			http.Error(w, "could not restore runner", 503)
			return
		}
		http.Error(w, "mode switch failed, previous mode restored", 500)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func runManaged(ctx context.Context, mode string, out, log io.Writer) error {
	port := -1
	if raw := os.Getenv("WMC_ADMIN_PORT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < -1 || n > 65535 {
			return errors.New("invalid WMC_ADMIN_PORT")
		}
		port = n
	}
	plan, err := (modeRequest{Mode: mode}).prepare(log)
	if err != nil {
		return err
	}
	if port == 0 {
		return plan.run(ctx, out, log, nil, nil)
	}
	listener, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(max(0, port))))
	if err != nil {
		return err
	}
	defer listener.Close()
	group, cancel := context.WithCancel(ctx)
	defer cancel()
	out = &runnerOutput{dst: out}
	c := &runnerController{ctx: group, out: out, log: log, failure: make(chan error, 1)}
	if err := c.start(plan); err != nil {
		return err
	}
	fmt.Fprintf(out, "Serving Runner admin at http://%s\n", listener.Addr())
	done := make(chan error, 1)
	go func() { done <- serveRecorder(group, listener, c) }()
	select {
	case err = <-done:
	case err = <-c.failure:
		cancel()
		err = errors.Join(err, <-done)
	}
	cancel()
	c.mu.Lock()
	defer c.mu.Unlock()
	return errors.Join(err, c.stop())
}
