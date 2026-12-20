// Package runnerext hosts trusted WireMock extensions in a private JVM per service.
package runnerext

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/services/rest"
)

//go:embed ExtensionHost.java
var hostSource []byte

type Config struct {
	JournalEntries      int
	LoggedResponseLimit *int
	java, core          string
	jars                []string
}

// Discover never executes code. The core path must be supplied explicitly
// by the operator, never through a downloaded manifest or a mode change.
func Discover(core, dir string) (*Config, error) {
	path, err := filepath.Abs(core)
	if err != nil || strings.ContainsAny(path, "*"+string(os.PathListSeparator)) || !regularJar(path) {
		return nil, errors.New("expected a WireMock Standalone JAR")
	}
	root, err := os.Lstat(dir)
	if err != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("expected a local extensions directory beside the manifest")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	cfg := &Config{core: path}
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".jar") {
			continue
		}
		jar, err := filepath.Abs(filepath.Join(dir, entry.Name()))
		if err != nil || !regularJar(jar) {
			return nil, errors.New("expected regular extension JAR files")
		}
		cfg.jars = append(cfg.jars, jar)
	}
	if len(cfg.jars) == 0 {
		return nil, errors.New("no JAR files found in extensions directory")
	}
	java := "java"
	if runtime.GOOS == "windows" {
		java += ".exe"
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		if !filepath.IsAbs(home) {
			return nil, errors.New("expected an absolute JAVA_HOME")
		}
		java = filepath.Join(home, "bin", java)
	}
	cfg.java, err = exec.LookPath(java)
	if err != nil {
		return nil, errors.New("extensions require a JDK 17+ installation in JAVA_HOME or PATH")
	}
	return cfg, nil
}

func regularJar(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".jar")
}

type Engine struct {
	openAPI      *rest.PlaybackOpenAPI
	graphQL      *rest.PlaybackGraphQL
	webhooks     *rest.PlaybackWebhooks
	groups       callbackGroups
	proxyOrigins runnerproxy.Origins
	sources      rest.PlaybackSources
	missing      func(stub, ref string)
	queries      map[int]*rest.PlaybackDataQuery
	limits       *rest.PlaybackRateLimits
	dir          string
	cmd          *exec.Cmd
	input        io.WriteCloser
	output       *bufio.Scanner
	gate         chan struct{}
	closeOnce    sync.Once
}

type response struct {
	BodyFile  bool
	Matched   bool
	callbacks func()
	Error     string
	Delivery  uint64
	Status    int
	Headers   http.Header
	Body      []byte
	Delay     int64
	Chunks    *models.ChunkedDelay
	Fault     models.ResponseFault
}

func (cfg *Config) Start(ctx context.Context, bundle []byte, opts SnapshotOptions) (*Engine, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "supermock-extensions-*")
	if err != nil {
		return nil, err
	}
	e := &Engine{dir: dir, webhooks: opts.Webhooks, proxyOrigins: opts.ProxyOrigins, sources: opts.Sources, missing: opts.Missing, gate: make(chan struct{}, 1)}
	started := false
	defer func() {
		if !started {
			e.Close()
		}
	}()
	src := filepath.Join(dir, "ExtensionHost.java")
	if err = os.WriteFile(src, hostSource, 0600); err != nil {
		return nil, err
	}
	args := []string{"-Xmx256m", "-Dfile.encoding=UTF-8",
		fmt.Sprintf("-Dsupermock.runner.journal=%d", cfg.JournalEntries),
		fmt.Sprintf("-Dsupermock.runner.proxy=%t", len(opts.ProxyOrigins) > 0),
		fmt.Sprintf("-Dsupermock.runner.openapi=%t", opts.OpenAPI != nil),
		fmt.Sprintf("-Dsupermock.runner.graphql=%t", opts.GraphQL != nil),
		fmt.Sprintf("-Dsupermock.runner.bodyFiles=%t", opts.BodyFiles != nil),
	}
	if cfg.LoggedResponseLimit != nil {
		args = append(args, fmt.Sprintf("-Dsupermock.runner.loggedResponseLimit=%d", *cfg.LoggedResponseLimit))
	}
	args = append(args, "--class-path", cfg.core, src)
	e.cmd = exec.Command(cfg.java, append(args, cfg.jars...)...)
	e.cmd.Dir = dir
	// Do not inherit API tokens, JVM injection options or a user classpath.
	e.cmd.Env = []string{}
	for _, name := range []string{"SystemRoot", "TEMP", "TMP", "TMPDIR", "LANG", "TZ"} {
		if value, ok := os.LookupEnv(name); ok {
			e.cmd.Env = append(e.cmd.Env, name+"="+value)
		}
	}
	e.input, err = e.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := e.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	e.output = bufio.NewScanner(output)
	e.output.Buffer(make([]byte, 64<<10), 32<<20)
	if err = e.cmd.Start(); err != nil {
		return nil, err
	}
	if err = e.LoadSnapshot(ctx, bundle, opts); err != nil {
		return nil, fmt.Errorf("start extension host with JDK 17+, WireMock Standalone and registered extensions: %w", err)
	}
	started = true
	return e, nil
}

func (e *Engine) Close() {
	e.closeOnce.Do(func() {
		if e.input != nil {
			_ = e.input.Close()
		}
		if e.cmd != nil && e.cmd.Process != nil {
			timer := time.AfterFunc(3*time.Second, func() { _ = e.cmd.Process.Kill() })
			_ = e.cmd.Wait()
			timer.Stop()
		}
		_ = os.RemoveAll(e.dir)
	})
}

type pendingLoad struct {
	loaderFiles LoaderFiles
	openAPI     *rest.PlaybackOpenAPI
	graphQL     *rest.PlaybackGraphQL
	groups      callbackGroups
	queries     map[int]*rest.PlaybackDataQuery
	limits      *rest.PlaybackRateLimits
}

func (e *Engine) Load(ctx context.Context, bundle []byte) error {
	return e.LoadSnapshot(ctx, bundle, SnapshotOptions{})
}

func (e *Engine) LoadSnapshot(ctx context.Context, bundle []byte, opts SnapshotOptions) error {
	var data struct {
		Mappings json.RawMessage `json:"mappings"`
	}
	if json.Unmarshal(bundle, &data) != nil || len(data.Mappings) == 0 || data.Mappings[0] != '[' {
		return errors.New("expected a mapping bundle")
	}
	queries, err := e.compileMappings(data.Mappings)
	if err != nil {
		return err
	}
	payload := data.Mappings
	if opts.RequireLoaderMappings || len(opts.BodyFiles) > 0 || len(opts.FileTemplates) > 0 {
		files := make(map[string][]byte)
		for i, set := range opts.FileTemplates {
			for path, body := range set.Files {
				files[fmt.Sprintf("%d/%s", i, path)] = body
			}
		}
		payload, err = json.Marshal(struct {
			Mappings              json.RawMessage   `json:"mappings"`
			BodyFiles             []int             `json:"bodyFiles"`
			Files                 map[string][]byte `json:"files"`
			RequireLoaderMappings bool              `json:"requireLoaderMappings,omitempty"`
		}{data.Mappings, opts.BodyFiles, files, opts.RequireLoaderMappings})
		if err != nil {
			return err
		}
	}
	_, err = e.send(ctx, 'L', payload, &pendingLoad{loaderFiles: opts.LoaderFiles, queries: queries, limits: opts.RateLimits, openAPI: opts.OpenAPI, graphQL: opts.GraphQL})
	if err == nil && opts.ReferencedSources != nil {
		// The host adds loader queries to the same set during the exchange.
		for _, query := range queries {
			opts.ReferencedSources[query.Source()] = true
		}
	}
	return err
}

func (e *Engine) compileMappings(rawMappings json.RawMessage) (map[int]*rest.PlaybackDataQuery, error) {
	// WireMock supplies defaults for missing objects. Preserve Runner's
	// validation contract so a partially written file cannot replace live stubs.
	var rules []struct {
		Name     string
		Request  *struct{ CustomMatcher json.RawMessage }
		Response *struct {
			ProxyBaseURL *string
			Transformers []string
		}
	}
	if json.Unmarshal(rawMappings, &rules) != nil {
		return nil, errors.New("invalid WireMock mapping objects")
	}
	queries := make(map[int]*rest.PlaybackDataQuery)
	for i, rule := range rules {
		if rule.Request == nil || rule.Response == nil {
			return nil, errors.New("expected request and response objects")
		}
		if base := rule.Response.ProxyBaseURL; base != nil {
			if err := e.proxyOrigins.ValidateBase(*base, slices.Contains(rule.Response.Transformers, "response-template")); err != nil {
				return nil, fmt.Errorf("mapping %d: %w", i+1, err)
			}
		}
		var matcher struct{ Name string }
		raw := rule.Request.CustomMatcher
		if len(raw) == 0 || json.Unmarshal(raw, &matcher) != nil || matcher.Name != "data-exists" {
			continue
		}
		query, err := rest.CompilePlaybackDataQuery(raw)
		if err != nil {
			return nil, fmt.Errorf("mapping %d: %w", i+1, err)
		}
		if e.sources[query.Source()] == nil && e.missing != nil {
			e.missing(rule.Name, query.Source())
		}
		queries[i] = query
	}
	return queries, nil
}

// Serialize updates with requests so no call can see half-loaded mappings.
// Delays are applied in Go after the worker has returned its result.
func (e *Engine) send(ctx context.Context, op byte, payload []byte, pending *pendingLoad) (response, error) {
	return e.withWorker(ctx, func() (response, error) { return e.exchange(ctx, op, payload, pending) })
}

func (e *Engine) withWorker(ctx context.Context, run func() (response, error)) (response, error) {
	select {
	case <-ctx.Done():
		return response{}, ctx.Err()
	case e.gate <- struct{}{}:
	}
	defer func() { <-e.gate }()
	return run()
}

// Call only while holding the worker gate.
func (e *Engine) exchange(ctx context.Context, op byte, payload []byte, pending *pendingLoad) (response, error) {
	var request bytes.Buffer
	request.WriteByte(op)
	if err := json.Compact(&request, payload); err != nil {
		return response{}, err
	}
	request.WriteByte('\n')
	timer := time.AfterFunc(45*time.Second, func() { _ = e.cmd.Process.Kill() })
	defer timer.Stop()
	var loaderErr, dataErr error
	var dispatch func()
	_, err := request.WriteTo(e.input)
	for err == nil && e.output.Scan() {
		line := e.output.Bytes()
		if op == 'L' && bytes.HasPrefix(line, []byte("~")) {
			var ack []byte
			ack, loaderErr = pending.resolveFiles(line[1:])
			if loaderErr != nil {
				ack = []byte("invalid")
			}
			_, err = e.input.Write(append(ack, '\n'))
			continue
		}
		if op == 'L' && bytes.HasPrefix(line, []byte("@")) {
			pending.groups, loaderErr = e.callbacks(line[1:])
			ack := "ok"
			if loaderErr != nil {
				ack = "invalid"
			}
			_, err = fmt.Fprintln(e.input, ack)
			continue
		}
		if op == 'R' && bytes.HasPrefix(line, []byte("%")) {
			_, err = fmt.Fprintln(e.input, e.graphResponse(line[1:]))
			continue
		}
		if op == 'R' && bytes.HasPrefix(line, []byte("&")) {
			dispatch = e.prepareCallbacks(line[1:])
			continue
		}
		if op == 'L' && bytes.HasPrefix(line, []byte("+")) {
			// Compile extension-provided predicates during reload, never from
			// HTTP request data. The worker rolls back on a negative reply.
			var extra map[int]*rest.PlaybackDataQuery
			extra, loaderErr = e.compileMappings(line[1:])
			ack := "ok\n"
			if loaderErr != nil {
				ack = "invalid\n"
			} else {
				for i, q := range extra {
					pending.queries[-1-i] = q
				}
			}
			_, err = io.WriteString(e.input, ack)
			continue
		}
		if op == 'L' && bytes.HasPrefix(line, []byte("#")) {
			var names []string
			loaderErr = json.Unmarshal(line[1:], &names)
			if loaderErr == nil {
				for _, name := range names {
					if loaderErr = pending.limits.ValidateName(name); loaderErr != nil {
						break
					}
				}
			}
			ack := "off"
			if loaderErr != nil {
				ack = "invalid"
			} else if pending.limits != nil {
				ack = "enabled"
			}
			_, err = fmt.Fprintln(e.input, ack)
			continue
		}
		if op == 'R' && bytes.HasPrefix(line, []byte("!")) {
			var name string
			retry := -1
			if json.Unmarshal(line[1:], &name) == nil {
				if seconds, limitErr := e.limits.Take(name); limitErr == nil {
					retry = seconds
				}
			}
			_, err = fmt.Fprintln(e.input, retry)
			continue
		}
		if op == 'R' && bytes.HasPrefix(line, []byte("?")) {
			rows, lookupErr := e.lookup(line[1:])
			if lookupErr != nil {
				// Let the worker finish this exchange before reporting the
				// original lookup failure to the HTTP handler.
				dataErr = lookupErr
				rows = "null"
			}
			_, err = io.WriteString(e.input, rows+"\n")
			continue
		}
		if op == 'R' && bytes.HasPrefix(line, []byte(">")) {
			var q runnerproxy.Request
			res := runnerproxy.Failure(http.StatusBadRequest)
			if json.Unmarshal(line[1:], &q) == nil {
				res = e.proxyOrigins.Forward(ctx, q)
			}
			err = json.NewEncoder(e.input).Encode(res)
			continue
		}
		if loaderErr != nil {
			return response{}, fmt.Errorf("extension mappings: %w", loaderErr)
		}
		if dataErr != nil {
			return response{}, dataErr
		}
		reply, err := decodeReply(line)
		reply.callbacks = dispatch
		if err == nil && op == 'L' {
			// Commit predicates and budgets together after JVM validation.
			e.queries, e.limits, e.groups = pending.queries, pending.limits, pending.groups
			e.openAPI = pending.openAPI
			e.graphQL = pending.graphQL
		}
		return reply, err
	}

	_ = e.cmd.Process.Kill()
	return response{}, errors.New("extension host stopped or exceeded the response limit")
}

func decodeReply(line []byte) (response, error) {
	var reply response
	if err := json.Unmarshal(line, &reply); err != nil {
		return response{}, errors.New("invalid extension host reply")
	}
	if reply.Error == "MissingLoaderMappings" {
		return response{}, errors.New("missing stub-mappings.yaml and no rules from MappingsLoaderExtension")
	}
	if reply.Error != "" {
		return response{}, fmt.Errorf("WireMock extension processing failed (%s)", reply.Error)
	}
	if reply.Status < 200 || reply.Status > 599 {
		return response{}, errors.New("invalid extension response status")
	}
	return reply, nil
}
