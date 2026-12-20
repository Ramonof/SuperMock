package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

type pullFile struct {
	path string
	body []byte
}

func syncAPIs(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "pull" && args[0] != "push" {
		return errors.New("use mock-apis pull|push [--profile NAME] (--all | SERVICE...)")
	}
	push := args[0] == "push"
	flags := flag.NewFlagSet("mock-apis "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	config := flags.String("config", "", "explicit service manifest")
	directory := flags.String("wiremock-dir", "", "directory containing wiremock.yaml (default .wiremock)")
	var profile, into, initialAPI string
	profileFlags(flags, &profile)
	all := flags.Bool("all", false, "select all configured services")
	var to string
	var overwrite, allowEmpty, includeRateLimits bool
	if push {
		flags.Func("to", "target cloud:ID or create a project with cloud:new", func(value string) error {
			if value == "" || to != "" {
				return errors.New("expected one destination project")
			}
			to = value
			return nil
		})
		flags.BoolVar(&allowEmpty, "allow-empty", false, "allow an empty bundle to clear all stubs of its protocol")
		flags.BoolVar(&overwrite, "overwrite", false, "replace remote mappings and local document counterparts without a previous pull")
	} else {
		flags.StringVar(&initialAPI, "api", "", "SuperMock server URL for a new manifest")
		flags.Func("into", "use the specified local service for a numeric source project ID", func(value string) error {
			if value == "" || into != "" {
				return errors.New("expected one destination service")
			}
			into = value
			return nil
		})
		flags.BoolVar(&includeRateLimits, "include-rate-limits", false, "download rate-limits.yaml for HTTP services")
		flags.BoolVar(&overwrite, "overwrite", false, "replace existing mapping and contract files")
	}
	keys, err := commandOperands(flags, args[1:])
	if err != nil {
		return err
	}
	defaults := []string{"config", "wiremock-dir", "profile"}
	if !push {
		defaults = append(defaults, "into")
	}
	if err := nestedDefaults(flags, "mock-apis", args[0], defaults...); err != nil {
		return err
	}
	if (*all && len(keys) != 0) || (!*all && len(keys) == 0) {
		return errors.New("choose --all or one or more service keys")
	}
	var source int
	if into != "" {
		if len(keys) != 1 || profile != "" {
			return errors.New("--into needs a single project number and no profile")
		}
		var err error
		source, err = localProjectID(keys[0])
		if err != nil {
			return err
		}
		keys = []string{into}
	}
	manifest, err := syncManifest(flags, *config, *directory)
	if err != nil {
		return err
	}
	var m recorderManifest
	original, err := readSyncFile(manifest, 4<<20)
	if errors.Is(err, os.ErrNotExist) && !push && !*all && profile == "" && into == "" {
		m.API = initialAPI
		m.Services = make(map[string]recorderService)
	} else {
		if err != nil {
			return err
		}
		m, err = parseRecorderManifest(manifest, profile, original)
		if err != nil {
			return err
		}
		if initialAPI != "" && strings.TrimSuffix(initialAPI, "/") != strings.TrimSuffix(m.API, "/") {
			return errors.New("use the API configured in the existing manifest")
		}
	}
	if *all {
		for key := range m.Services {
			keys = append(keys, key)
		}
		sort.Strings(keys)
	}
	client, err := newAdminClient(m.API)
	if err != nil {
		return err
	}
	if push {
		return client.pushMappings(ctx, stdout, manifest, original, profile, m, keys, to, overwrite, allowEmpty)
	}
	if into != "" {
		if _, ok := m.Services[into]; !ok {
			return fmt.Errorf("unknown destination service %q", into)
		}
	}
	selection, err := client.selectPull(ctx, manifest, original, m, keys, profile == "" && into == "")
	if err != nil {
		return err
	}
	var files []pullFile
	createOnly := make(map[string]bool)
	dirs := make(map[string]bool)
	total := 0
	// Finish all network reads and conflict checks before publishing anything.
	for _, key := range selection.keys {
		svc, ok := m.Services[key]
		if !ok {
			return fmt.Errorf("unknown service %q", key)
		}
		if source > 0 {
			svc.Project = source
		}
		if svc.Project <= 0 {
			return fmt.Errorf("service %q needs a project number", key)
		}
		dir, err := pullDirectory(manifest, key, svc.Path)
		if err != nil {
			return fmt.Errorf("service %q: %w", key, err)
		}
		normalized := strings.ToLower(dir)
		if dirs[normalized] {
			return fmt.Errorf("duplicate output directory %q", dir)
		}
		dirs[normalized] = true
		batch, discovered := selection.batches[key]
		if !discovered {
			batch, err = client.readService(ctx, svc, dir)
			if err != nil {
				return fmt.Errorf("service %q: %w", key, err)
			}
		}
		if includeRateLimits && !strings.EqualFold(svc.Type, "grpc") {
			settings, err := client.pullRateLimits(ctx, svc.Project, batch[0].body)
			if err != nil {
				return fmt.Errorf("service %q: %w", key, err)
			}
			// Keep the version marker last. Rate settings are local inputs,
			// not contract documents to write back on a mappings push.
			batch = slices.Insert(batch, len(batch)-1, pullFile{filepath.Join(dir, "rate-limits.yaml"), settings})
		}
		for _, f := range batch {
			info, err := os.Lstat(f.path)
			if err == nil {
				if discovered || !info.Mode().IsRegular() || !overwrite {
					return fmt.Errorf("refusing to replace %s (use --overwrite for regular files)", f.path)
				}
				if f.body == nil {
					return fmt.Errorf("no remote document for %s; move the local file before pulling", f.path)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if f.body == nil {
				continue
			}
			total += len(f.body)
			if total > 64<<20 {
				return errors.New("pull exceeds 64 MiB; select fewer services")
			}
			createOnly[f.path] = discovered
			files = append(files, f)
		}
	}
	if selection.edit != nil {
		unlock, err := selection.edit.lock()
		if err != nil {
			return err
		}
		defer unlock()
	}
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := f.publish(overwrite && !createOnly[f.path]); err != nil {
			return err
		}
		fmt.Fprintln(stdout, f.path)
	}
	if selection.edit != nil {
		if err := selection.edit.save(); err != nil {
			return err
		}
		fmt.Fprintln(stdout, manifest)
	}
	return nil
}

func pullDirectory(config, key, path string) (string, error) {
	if path == "" {
		path = key
	}
	if !filepath.IsLocal(path) || filepath.Clean(path) == "." {
		return "", errors.New("expected a service directory beneath the manifest directory")
	}
	dir := filepath.Dir(config)
	for _, part := range strings.Split(filepath.Clean(path), string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err == nil && (!info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
			return "", fmt.Errorf("unsafe output directory %q", dir)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return dir, nil
}

func (c *adminClient) readService(ctx context.Context, svc recorderService, dir string) ([]pullFile, error) {
	base := "/projects/" + strconv.Itoa(svc.Project)
	var document, endpoint string
	switch strings.ToLower(svc.Type) {
	case "", "rest", "http":
		document, endpoint = "openapi.yaml", "/openapi-contract"
	case "graphql":
		document, endpoint = "schema.graphql", "/graphql-schema"
	case "grpc":
		return c.readGRPCService(ctx, base, dir, svc.Project)
	case "unstructured":
	default:
		return nil, fmt.Errorf("unsupported pull type %q", svc.Type)
	}
	files, _, err := c.readHTTPMappings(ctx, base, dir)
	if err != nil {
		return nil, err
	}
	if endpoint != "" {
		doc, err := c.download(ctx, base+endpoint, 2<<20, true)
		if err != nil {
			return nil, err
		}
		files = append(files, pullFile{filepath.Join(dir, document), doc})
	}
	if document == "schema.graphql" {
		// A project can expose GraphQL and OpenAPI simultaneously.
		path := filepath.Join(dir, "openapi.yaml")
		if _, err := os.Lstat(path); err == nil {
			doc, err := c.download(ctx, base+"/openapi-contract", 2<<20, true)
			if err != nil {
				return nil, err
			}
			files = append(files, pullFile{path, doc})
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	return c.versionedHTTPFiles(dir, svc.Project, files), nil
}

func (c *adminClient) readHTTPMappings(ctx context.Context, base, dir string) ([]pullFile, bool, error) {
	data, err := c.download(ctx, base+"/wiremock", 20<<20, false)
	if err != nil {
		return nil, false, err
	}
	var bundle struct {
		Mappings []json.RawMessage `json:"mappings"`
	}
	if json.Unmarshal(data, &bundle) != nil || bundle.Mappings == nil {
		return nil, false, errors.New("invalid mappings response")
	}
	// JSON is a YAML subset. Keep numbers and template strings byte-for-byte.
	files := []pullFile{{filepath.Join(dir, "stub-mappings.yaml"), data}}
	return files, len(bundle.Mappings) > 0, nil
}

func (c *adminClient) download(ctx context.Context, path string, limit int64, optional bool) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", c.base+path, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Authorization", "Bearer "+c.token)
	res, err := c.client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if optional && res.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s returned HTTP %d", path, res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit || len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("invalid response size from %s", path)
	}
	return data, nil
}

func (p pullFile) publish(overwrite bool) error {
	dir := filepath.Dir(p.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".pull-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	return publishTemp(f, p.path, p.body, overwrite)
}

func commandOperands(flags *flag.FlagSet, args []string) ([]string, error) {
	var keys []string
	for rest := args; len(rest) > 0; {
		if err := flags.Parse(rest); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			break
		}
		keys = append(keys, flags.Arg(0))
		rest = flags.Args()[1:]
	}
	return keys, nil
}

// Keep record.yaml working for older projects, but never guess the target
// server when both conventions are present.
func syncManifest(flags *flag.FlagSet, config, dir string) (string, error) {
	var explicitFile, explicitDir bool
	flags.Visit(func(f *flag.Flag) {
		explicitFile = explicitFile || f.Name == "config"
		explicitDir = explicitDir || f.Name == "wiremock-dir"
	})
	if explicitFile && explicitDir || explicitFile && config == "" || explicitDir && dir == "" {
		return "", errors.New("choose --config FILE or --wiremock-dir DIRECTORY")
	}
	if explicitFile {
		return config, nil
	}
	if explicitDir {
		return filepath.Join(dir, "wiremock.yaml"), nil
	}
	standard := filepath.Join(".wiremock", "wiremock.yaml")
	const legacy = "record.yaml"
	_, err := os.Lstat(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return standard, nil
	}
	if err != nil {
		return "", err
	}
	if _, err = os.Lstat(standard); errors.Is(err, os.ErrNotExist) {
		return legacy, nil
	}
	if err != nil {
		return "", err
	}
	return "", errors.New("both record.yaml and .wiremock/wiremock.yaml exist; select --config or --wiremock-dir")
}

func (c *adminClient) pullRateLimits(ctx context.Context, project int, mappings []byte) ([]byte, error) {
	data, err := c.download(ctx, "/projects/"+strconv.Itoa(project)+"/rate-limits", 1<<20, false)
	if err != nil {
		return nil, err
	}
	if !json.Valid(data) {
		return nil, errors.New("invalid rate limits response")
	}
	settings, err := decodePlaybackLimits(data)
	if err != nil || settings.Validate() != nil {
		return nil, errors.New("invalid rate limits settings")
	}
	// Mappings and limits come from separate reads. A concurrent rename
	// must not publish a directory that cannot start locally.
	var doc struct {
		Mappings []struct {
			Response struct {
				Transformers []string `json:"transformers"`
				Parameters   struct {
					Name string `json:"rateLimitName"`
				} `json:"transformerParameters"`
			} `json:"response"`
		} `json:"mappings"`
	}
	if json.Unmarshal(mappings, &doc) != nil {
		return nil, errors.New("invalid mapping rate limit reference")
	}
	for i, m := range doc.Mappings {
		if slices.Contains(m.Response.Transformers, "rate-limit") {
			if _, ok := settings.Limits[m.Response.Parameters.Name]; !ok {
				return nil, fmt.Errorf("mapping %d references a missing rate limit", i+1)
			}
		}
	}
	return data, nil
}
