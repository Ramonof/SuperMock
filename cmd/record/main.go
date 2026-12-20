package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"SuperStub/internal/runnerotel"
	"SuperStub/internal/services/rest"
	"SuperStub/internal/storage"
	"github.com/google/uuid"
)

type options struct {
	playbackProtocols *http.Protocols
	telemetry         *runnerotel.Provider
	requestLog        requestLog
	grpcPlayback      *localGRPC
	adminPort         int
	control           *recordingAdmin
	playback          http.Handler
	interactive       *interactiveRecording
	backfill          *localServiceRef
	httpsPort         int
	serverPEM         string
	serverStore       *listenerCertificate
	autoTLS           bool
	tlsCertOut        string
	policy            duplicatePolicy
	batchLimits
	forwardOnly    bool
	bundle         bool
	descriptor     string
	name           string
	target         rest.LocalRecordingTarget
	port, project  int
	directory, api string
}

func clientCertificateFlags(flags *flag.FlagSet, file *string, single bool) {
	set := func(value string) error {
		if *file != "" || strings.TrimSpace(value) == "" {
			return errors.New("choose one nonempty client certificate path")
		}
		*file = value
		return nil
	}
	flags.Func("client-certificate", "client certificate and key in PEM format for HTTPS upstreams", set)
	flags.Func("c", "alias for --client-certificate", set)
	if single {
		flags.Func("cert", "alias for --client-certificate, optionally with --key", set)
	}
}

func parseOptions(args []string, stderr io.Writer) (options, error) {
	if len(args) > 0 && args[0] == "record" {
		args = args[1:]
	}
	var o options
	flags := flag.NewFlagSet("record", flag.ContinueOnError)
	flags.SetOutput(stderr)
	requestLogFlags(flags, &o.requestLog.level)
	o.batchLimits.flags(flags)
	importConfigFlag(flags, &o.policy, &o.target.Rules)
	var to string
	flags.Func("to", "destination local (interactive), local:SERVICE or cloud:PROJECT", func(value string) error {
		if value == "" || to != "" {
			return errors.New("expected one nonempty recording destination")
		}
		to = value
		return nil
	})
	config := flags.String("config", "", "service manifest for local:SERVICE")
	wiremockDir := flags.String("wiremock-dir", "", "directory containing wiremock.yaml for local:SERVICE")
	o.port = 8000
	portSet := false
	setPort := func(raw string) error {
		if portSet {
			return errors.New("choose only one proxy port option")
		}
		portSet = true
		if raw == "random" || raw == "-1" {
			o.port = 0
			return nil
		}
		port, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return errors.New("expected a port from 0 to 65535, -1 or random")
		}
		o.port = int(port)
		return nil
	}
	flags.Func("reverse-proxy-port", "local port (default 8000, 0, -1 or random selects a free port)", setPort)
	flags.Func("p", "alias for --reverse-proxy-port", setPort)
	clientCertificateFlags(flags, &o.target.CertFile, true)
	store := clientStoreFlags(flags)
	flags.StringVar(&o.target.URL, "target", "", "upstream HTTP(S) base URL")
	flags.BoolVar(&o.target.NoRewriteOriginHostname, "no-rewrite-origin-hostname", false, "keep original hostnames in live responses")
	flags.Func("port", "alias for --reverse-proxy-port", setPort)
	flags.StringVar(&o.directory, "out", "", "directory for WireMock JSON mappings")
	flags.StringVar(&o.api, "api", "", "SuperMock server URL (defaults to http://127.0.0.1:8080 for a project)")
	flags.IntVar(&o.project, "project", 0, "destination SuperMock project ID; use SUPERMOCK_TOKEN for authentication")
	flags.StringVar(&o.target.KeyFile, "key", "", "client private key when stored in a separate PEM file")
	flags.StringVar(&o.target.CAFile, "ca", "", "trusted upstream CA bundle in PEM format")
	operands, err := commandOperands(flags, args)
	if err != nil {
		return o, err
	}
	if err = runnerDefaults(flags, "WMC_RECORD_", "request-log-level", "reverse-proxy-port", "no-rewrite-origin-hostname", "config", "wiremock-dir", "max-batch-requests", "max-batch-bytes", "import-config-file", "client-certificate", "client-certificate-store", "client-certificate-store-password", "client-certificate-store-alias"); err != nil {
		return o, err
	}
	explicit := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { explicit[f.Name] = true })
	if len(operands) > 1 || len(operands) == 1 && explicit["target"] {
		return o, errors.New("expected one upstream URL")
	}
	if len(operands) == 1 {
		o.target.URL = operands[0]
	}
	if to != "" && (explicit["project"] || explicit["out"]) {
		return o, errors.New("choose one of --to, --project or --out")
	}
	if err = store.validate(o.target.CertFile, o.target.KeyFile); err != nil {
		return o, err
	}
	if store.file != "" {
		if !strings.HasPrefix(strings.ToLower(o.target.URL), "https://") {
			return o, errors.New("client certificate store requires an HTTPS target")
		}
		if o.target.ClientCertificate, err = store.load(); err != nil {
			return o, err
		}
	}
	if err = o.recordingDestination(to, *config, *wiremockDir); err != nil {
		return o, err
	}
	err = o.validate()
	return o, err
}

func (o *options) validate() error {
	if o.requests < 0 || o.bytes < 0 {
		return errors.New("recording batch limits must be nonnegative")
	}
	if o.target.URL == "" || o.port < 0 || o.port > 65535 {
		return errors.New("use a target URL and a port between 0 and 65535")
	}
	if o.forwardOnly {
		return nil
	}
	if o.policy != "" && !o.bundle && (o.project <= 0 || o.descriptor != "") {
		return errors.New("duplicatePolicy requires a local bundle or an HTTP project")
	}
	if o.interactive != nil {
		if o.requests != 0 || o.bytes != 0 {
			return errors.New("interactive --to=local does not support batching; select local:SERVICE")
		}
		return nil
	}
	local, remote := o.directory != "", o.project > 0
	if o.project < 0 || local == remote || local && o.api != "" {
		return errors.New("choose -out DIRECTORY or -project ID with optional -api URL")
	}
	return nil
}

type adminClient struct {
	base, token string
	client      *http.Client
}

func newAdminClient(api string) (*adminClient, error) {
	cfg, err := readCLIConfig()
	if err != nil {
		return nil, err
	}
	endpoint, token, err := cfg.credentials(api)
	if err != nil {
		return nil, err
	}
	return &adminClient{base: endpoint + "/api/v1", token: token, client: managementHTTPClient()}, nil
}

// Only management requests carry the integration name. Recordings and
// arbitrary HTTP calls made with MCP use their own transports.
type managementTransport string

func (agent managementTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("User-Agent", string(agent))
	return http.DefaultTransport.RoundTrip(req)
}

func managementHTTPClient() *http.Client {
	agent := "SuperMockCLI/" + cliVersion
	client := strings.TrimSpace(os.Getenv("WMC_CLIENT"))
	if client != "" && strings.IndexFunc(client, unicode.IsControl) == -1 {
		name := []rune(client)
		agent += " " + string(name[:min(len(name), 200)])
	}
	return &http.Client{Transport: managementTransport(agent), Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (c *adminClient) post(ctx context.Context, path string, data []byte) (*http.Response, error) {
	return c.postAs(ctx, path, data, "application/json")
}

func (c *adminClient) postAs(ctx context.Context, path string, data []byte, mediaType string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, "POST", c.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	r.Header.Set("Content-Type", mediaType)
	return c.client.Do(r)
}

type mappingSink func(context.Context, string, []byte) error

func (o options) importEndpoint() (string, error) {
	resource := "/wiremock"
	if o.descriptor != "" {
		resource = "/grpc/stub"
	} else if o.policy != "" {
		resource += "/recordings?duplicatePolicy=" + url.QueryEscape(string(o.policy))
		if o.policy == createScenarios {
			id, err := uuid.NewRandom()
			if err != nil {
				return "", err
			}
			resource += "&session=" + id.String()
		}
	}
	return "/projects/" + strconv.Itoa(o.project) + resource, nil
}

func (o options) sink() (mappingSink, error) {
	if o.interactive != nil {
		return o.interactive.save, nil
	}
	if o.bundle {
		if o.backfill != nil {
			return o.backfill.prepare(o.directory, o.policy)
		}
		return localMappingSinkWithPolicy(o.directory, o.policy)
	}
	if o.directory != "" {
		if err := os.MkdirAll(o.directory, 0700); err != nil {
			return nil, err
		}
		return func(_ context.Context, name string, data []byte) error {
			return saveFile(o.directory, name, data)
		}, nil
	}
	admin, err := newAdminClient(o.api)
	if err != nil {
		return nil, err
	}
	endpoint, err := o.importEndpoint()
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, name string, data []byte) error {
		res, err := admin.post(ctx, endpoint, data)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode == 200 && o.policy != "" {
			var result struct {
				Changed *int `json:"changed"`
			}
			if err := json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&result); err != nil || result.Changed == nil || *result.Changed < 0 {
				return errors.New("invalid recording response from project")
			}
			if *result.Changed == 0 && o.policy == ignoreDuplicates && name != "" {
				return storage.ErrConflict
			}
			return nil
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		// Ordinary imports split on conflicts. An explicit policy is already
		// applied atomically by the server, so never split or hide its 409.
		if res.StatusCode == 409 && o.policy == "" {
			return storage.ErrConflict
		}
		if res.StatusCode != 200 {
			return fmt.Errorf("project import returned HTTP %d", res.StatusCode)
		}
		return nil
	}, nil
}

// Publish only complete files and preserve existing captures across sessions
// and concurrently running recorders writing to this directory.
func saveFile(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".record-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	path := filepath.Join(dir, fmt.Sprintf("%x.json", sha256.Sum256([]byte(name))))
	err = publishTemp(f, path, data, false)
	if errors.Is(err, os.ErrExist) {
		return storage.ErrConflict
	}
	return err
}

// publishTemp closes the temporary file before publishing it. The caller
// removes the temporary name on return, including on errors.
func publishTemp(f *os.File, path string, data []byte, overwrite bool) error {
	_, err := f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if overwrite {
		return os.Rename(f.Name(), path)
	}
	return os.Link(f.Name(), path)
}

func (o options) handler(stderr io.Writer) (http.Handler, func(context.Context) error, error) {
	if o.forwardOnly {
		handler, err := o.target.Handler(nil)
		return handler, nil, err
	}
	var sink mappingSink
	disposition := "created"
	handler, err := o.target.Handler(func(ctx context.Context, name string, data []byte) (string, error) {
		err := sink(ctx, name, data)
		if err != nil && !errors.Is(err, storage.ErrConflict) {
			fmt.Fprintln(stderr, "Could not save recording:", err)
		}
		return disposition, err
	})
	if err != nil {
		return nil, nil, err
	}
	sink, err = o.sink()
	if err != nil {
		return nil, nil, err
	}
	var flush func(context.Context) error
	if o.interactive != nil || o.requests > 0 || o.bytes > 0 {
		b := recordingBatch{limits: o.batchLimits, sink: sink, project: o.project > 0, bundle: o.bundle}
		if o.interactive != nil {
			b.bufferLimit = bundleLimit
		}
		o.control.register(&b)
		sink, flush = b.add, b.flush
		disposition = "accepted"
	}
	return handler, flush, err
}

func serveRecorder(ctx context.Context, listener net.Listener, handler http.Handler) error {
	return serveWithProtocols(ctx, listener, handler, nil)
}

func serveWithProtocols(ctx context.Context, listener net.Listener, handler http.Handler, protocols *http.Protocols) error {
	server := &http.Server{Handler: handler, Protocols: protocols, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			server.Close()
			return err
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}

func main() {
	err := invokeCLI(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runCommand(args []string, stdout, stderr io.Writer) error {
	if handled, err := commandInfo(args, stdout); handled {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if len(args) == 0 {
		mode, err := runnerMode()
		if err != nil {
			return err
		}
		if mode != "" {
			return runManaged(ctx, mode, stdout, stderr)
		}
	}
	if len(args) > 0 {
		switch args[0] {
		case "completion":
			return completionCommand(args[1:], os.Stdin, stdout, stderr)
		case "login":
			return loginCommand(ctx, args[1:], os.Stdin, stdout, stderr)
		case "whoami":
			return whoamiCommand(ctx, args[1:], stdout, stderr)
		case "logout":
			return logoutCommand(args[1:], stdout, stderr)
		case "config":
			return configCommand(args[1:], os.Stdin, stdout, stderr)
		case "templates":
			return templatesCommand(ctx, args[1:], os.Stdin, stdout, stderr)
		case "import":
			return importCommand(ctx, args[1:], stdout, stderr)
		case "serve":
			return runPlaybackMode(ctx, args[1:], stdout, stderr, true)
		case "run":
			return runPlayback(ctx, args[1:], stdout, stderr)
		case "data-sources":
			return dataSourcesCommand(ctx, args[1:], os.Stdin, stdout, stderr)
		case "mcp":
			return runMCP(ctx, args[1:], stderr)
		case "open-api", "graphql":
			return documentCommand(ctx, args, os.Stdin, stdout, stderr)
		case "environments":
			return createEnvironment(ctx, args[1:], stdout, stderr)
		case "mock-apis":
			return mockAPIsCommand(ctx, args[1:], os.Stdin, stdout, stderr)
		}
	}
	services, err := parseServices(args, stderr)
	if err != nil {
		return err
	}
	input, statErr := os.Stdin.Stat()
	terminal := statErr == nil && input.Mode()&os.ModeCharDevice != 0
	for i := range services {
		if services[i].requestLog.level == "" && terminal {
			services[i].requestLog.level = defaultRequestLog(stderr)
		}
	}
	if len(services) == 1 && services[0].interactive != nil {
		if !terminal {
			return errors.New("--to=local requires a terminal; use --to=local:SERVICE for unattended recording")
		}
		return runInteractive(ctx, services[0], os.Stdin, stdout, stderr)
	}
	if terminal {
		fmt.Fprintln(stderr, "Press Enter or Ctrl+C to stop recording.")
		go func() {
			if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err == nil {
				stop()
			}
		}()
	}
	return run(ctx, services, stdout, stderr)
}
