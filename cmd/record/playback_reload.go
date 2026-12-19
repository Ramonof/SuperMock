package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"SuperStub/internal/services/rest"
)

type playbackSnapshot struct {
	hash    [sha256.Size]byte
	handler http.Handler
}

type playbackService struct {
	config, key, path, name string
	allowMissing            bool
	current                 atomic.Pointer[playbackSnapshot]
}

func (s *playbackService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A single request always observes one complete version, even while a new
	// file is being validated or an earlier response is delayed.
	s.current.Load().handler.ServeHTTP(w, r)
}

// Called at startup, then under the group's reload lock. Recheck directory
// components on every reload in case an editor has replaced a directory.
func (s *playbackService) reload() (bool, error) {
	dir, err := pullDirectory(s.config, s.key, s.path)
	if err != nil {
		return false, err
	}
	file := filepath.Join(dir, "stub-mappings.yaml")
	raw, err := readExchangeFile(file, bundleLimit)
	if err != nil {
		// During initial setup the editor may not have created a bundle yet.
		// Deletion after a successful load must never clear existing stubs.
		if _, statErr := os.Lstat(file); s.allowMissing && s.current.Load() == nil && os.IsNotExist(statErr) {
			raw = []byte("mappings: []")
		} else {
			return false, errors.New("cannot read stub-mappings.yaml as a non-empty regular file within 20 MiB")
		}
	}
	hash := sha256.Sum256(raw)
	if old := s.current.Load(); old != nil && old.hash == hash {
		return false, nil
	}
	data, err := parseMappingBundle(raw, true)
	if err != nil {
		return false, errors.New("invalid stub-mappings.yaml bundle")
	}
	handler, err := rest.NewPlayback(data)
	if err != nil {
		return false, err
	}
	s.current.Store(&playbackSnapshot{hash, handler})
	return true, nil
}

type playbackGroup struct {
	mu       sync.Mutex
	services []*playbackService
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
	if r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+r.Host {
		http.Error(w, "cross-origin reload denied", 403)
		return
	}
	results, status := g.reload()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"results": results})
}

func (g *playbackGroup) watch(ctx context.Context, log io.Writer) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	last := make([]string, len(g.services))
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			results, _ := g.reload()
			for i, result := range results {
				switch result.Outcome {
				case "failed":
					if last[i] != result.Error {
						fmt.Fprintf(log, "Warning: %s: %s; keeping previous mappings\n", result.Service, result.Error)
					}
				case "reloaded":
					fmt.Fprintf(log, "Reloaded %s\n", result.Service)
				}
				last[i] = result.Error
			}
		}
	}
}
