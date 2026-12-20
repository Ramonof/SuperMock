package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"SuperStub/internal/httpdelivery"
	"SuperStub/internal/runnerext"
	"SuperStub/internal/runnerproxy"
	"SuperStub/internal/services/rest"
)

type playbackSnapshot struct {
	referencedSources map[string]bool
	fileWatches       fileWatches
	schema            playbackSchemaFile
	implicitMappings  bool
	contract          playbackContractFile
	limits            playbackLimitFile
	files             bodyFileHashes
	hash              [sha256.Size]byte
	handler           http.Handler
}

type playbackService struct {
	chunked                 string
	disableGzip             bool
	graphQL                 bool
	validationMode          string
	webhooks                *rest.PlaybackWebhooks
	proxyOrigins            runnerproxy.Origins
	useExtensions           bool
	initial                 []byte
	initialOptions          runnerext.SnapshotOptions
	engine                  *runnerext.Engine
	rpc                     *localGRPC
	config, key, path, name string
	catalog                 *playbackCatalog
	logger                  *log.Logger
	allowMissing            bool
	current                 atomic.Pointer[playbackSnapshot]
}

func (s *playbackService) missingSource(stub, ref string) {
	if s.logger != nil {
		s.logger.Printf("Warning: service %q: stub %q has no local CSV source %q", s.name, stub, ref)
	}
}

func (s *playbackService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Reject loops before a nested request can wait on the same JVM.
	if len(s.proxyOrigins) > 0 && r.Header.Get(runnerproxy.Hop) != "" {
		http.Error(w, "Runner proxy loop", http.StatusLoopDetected)
		return
	}
	// A single request always observes one complete version, even while a new
	// file is being validated or an earlier response is delayed.
	snapshot := s.current.Load()
	request, status := runnerproxy.DecodeGzip(r)
	if status != 0 {
		http.Error(w, http.StatusText(status), status)
		return
	}
	if r.URL.Path == "/__admin" || strings.HasPrefix(r.URL.Path, "/__admin/") {
		snapshot.handler.ServeHTTP(w, request)
		return
	}
	httpdelivery.ServeHTTP(w, request, snapshot.handler, s.chunked, s.disableGzip)
}

// Called at startup, then under the group's reload lock. Recheck directory
// components on every reload in case an editor has replaced a directory.
func (s *playbackService) reload() (bool, error) {
	dir, err := pullDirectory(s.config, s.key, s.path)
	if err != nil {
		return false, err
	}
	if s.rpc != nil {
		return s.rpc.reload(dir)
	}
	old := s.current.Load()
	schema, err := s.readSchema(dir, old)
	if err != nil {
		return false, err
	}
	implicit := false
	file := filepath.Join(dir, "stub-mappings.yaml")
	raw, err := readExchangeFile(file, bundleLimit)
	if err != nil {
		// During initial setup the editor may not have created a bundle yet.
		// Deletion after a successful load must never clear existing stubs.
		// An extension may be the only source of mappings. The JVM must
		// confirm that it actually loaded rules before accepting this case.
		noBundle := (schema.hash != [sha256.Size]byte{} || s.useExtensions) && (old == nil || old.implicitMappings)
		if _, statErr := os.Lstat(file); (noBundle || s.allowMissing && old == nil) && os.IsNotExist(statErr) {
			implicit = true
			raw = []byte("mappings: []")
		} else {
			return false, errors.New("cannot read stub-mappings.yaml as a non-empty regular file within 20 MiB")
		}
	}
	hash := sha256.Sum256(raw)
	var previous playbackLimitFile
	if old != nil {
		previous = old.limits
	}
	limits, err := readPlaybackLimits(dir, previous)
	if err != nil {
		return false, err
	}
	contract, err := s.readContract(dir, old)
	if err != nil {
		return false, err
	}
	if old != nil && old.implicitMappings == implicit && old.schema.hash == schema.hash && old.hash == hash && old.limits.hash == limits.hash && old.contract.hash == contract.hash && old.files.unchanged(dir) && old.fileWatches.unchanged(dir) {
		return false, nil
	}
	data, err := parseMappingBundle(raw, true)
	if err != nil {
		return false, errors.New("invalid stub-mappings.yaml bundle")
	}
	var indexes []int
	var track *[]int
	if s.chunked == "body_file" {
		indexes = []int{}
		track = &indexes
	}
	refs := make(map[string]bool)
	catalog := playbackFileCatalog{java: s.useExtensions}
	data, files, err := expandBodyFiles(dir, data, track, &catalog)
	if err != nil {
		return false, err
	}
	if s.useExtensions {
		if files == nil {
			files = make(bodyFileHashes)
		}
		// Loader-only templates can introduce new watches after JVM startup.
		if catalog.watches == nil {
			catalog.watches = make(fileWatches)
		}
		opts := runnerext.SnapshotOptions{
			PlaybackOptions: rest.PlaybackOptions{
				ReferencedSources: refs, FileTemplates: catalog.templates, BodyFiles: indexes, RateLimits: limits.limits,
				OpenAPI: contract.validator, GraphQL: schema.graphQL, Sources: s.catalog.byID,
				Missing: s.missingSource, ProxyOrigins: s.proxyOrigins, Webhooks: s.webhooks,
			},
			LoaderFiles:           catalog.loaderFiles(dir, files, len(data)),
			RequireLoaderMappings: implicit && schema.hash == [sha256.Size]byte{} && !s.allowMissing,
		}
		if s.engine == nil {
			s.initial = data
			s.initialOptions = opts
		} else if err := s.engine.LoadSnapshot(context.Background(), data, opts); err != nil {
			return false, err
		}
		s.current.Store(&playbackSnapshot{referencedSources: refs, fileWatches: catalog.watches, schema: schema, implicitMappings: implicit, hash: hash, files: files, contract: contract, handler: s.engine, limits: limits})
		return true, nil
	}
	var sources rest.PlaybackSources
	if s.catalog != nil {
		sources = s.catalog.byID
	}
	handler, err := rest.NewPlaybackWithOptions(data, rest.PlaybackOptions{
		ReferencedSources: refs, FileTemplates: catalog.templates, BodyFiles: indexes, Sources: sources, Missing: s.missingSource, ProxyOrigins: s.proxyOrigins, Webhooks: s.webhooks, RateLimits: limits.limits, OpenAPI: contract.validator, GraphQL: schema.graphQL,
	})
	if err != nil {
		return false, err
	}
	s.current.Store(&playbackSnapshot{referencedSources: refs, fileWatches: catalog.watches, schema: schema, implicitMappings: implicit, hash: hash, files: files, contract: contract, handler: handler, limits: limits})
	return true, nil
}

type playbackGroup struct {
	webhooks   *rest.PlaybackWebhooks
	extensions *runnerext.Config
	catalog    *playbackCatalog
	logger     *log.Logger
	mu         sync.Mutex
	services   []*playbackService
}

type reloadResult struct {
	Service string `json:"service"`
	Outcome string `json:"outcome"`
	Error   string `json:"error,omitempty"`
}

func (g *playbackGroup) reload() ([]reloadResult, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	status := http.StatusOK
	results := make([]reloadResult, 0, len(g.services))
	for _, service := range g.services {
		changed, err := service.reload()
		result := reloadResult{Service: service.name, Outcome: "unchanged"}
		if err != nil {
			result.Outcome = "failed"
			result.Error = err.Error()
			status = http.StatusInternalServerError
		} else if changed {
			result.Outcome = "reloaded"
		}
		results = append(results, result)
	}
	return results, status
}

func (g *playbackGroup) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path != "/v1/serve/reload" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "expected POST", 405)
		return
	}
	if !localAdminRequest(r) {
		http.Error(w, "cross-origin reload denied", 403)
		return
	}
	results, status := g.reload()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}

func (g *playbackGroup) watch(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	last := make([]string, len(g.services))
	warnings := make(map[*localCSV]string)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			// Manual reload only touches mappings. Updating a shared CSV must
			// leave every service's scenario state intact.
			if g.catalog != nil {
				g.catalog.refresh(g.logger, warnings, g.services...)
			}
			results, _ := g.reload()
			for i, result := range results {
				switch result.Outcome {
				case "failed":
					if last[i] != result.Error {
						g.logger.Printf("Warning: %s: %s; keeping previous mappings", result.Service, result.Error)
					}
				case "reloaded":
					g.logger.Printf("Reloaded %s", result.Service)
				}
				last[i] = result.Error
			}
		}
	}
}
