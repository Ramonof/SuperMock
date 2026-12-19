package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type batchStore struct {
	capturedStubs
	sizes []int
}

func (s *batchStore) SaveStubs(_ context.Context, stubs []models.RestStub) error {
	s.sizes = append(s.sizes, len(stubs))
	for _, existing := range s.saved {
		for _, stub := range stubs {
			if existing.Name == stub.Name {
				return storage.ErrConflict
			}
		}
	}
	s.saved = append(s.saved, stubs...)
	return nil
}

func TestRecorderBatchThresholdAndShutdown(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "batch-test")
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("project=%t", remote), func(t *testing.T) {
			store := &batchStore{}
			service := rest.New(nil, store, store, nil, nil)
			router := mux.NewRouter()
			var mu sync.Mutex
			router.HandleFunc("/api/v1/projects/{project_id}/wiremock", func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Header.Get("Authorization") != "Bearer batch-test" {
					t.Error("missing management token")
				}
				imported := httptest.NewRecorder()
				service.ImportWireMock(imported, r)
				if imported.Code != 200 && imported.Code != 409 {
					t.Errorf("import returned %d: %s", imported.Code, imported.Body.String())
				}
				w.WriteHeader(imported.Code)
				w.Write(imported.Body.Bytes())
			})
			admin := httptest.NewServer(router)
			defer admin.Close()
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.URL.Path) }))
			defer up.Close()
			dir := t.TempDir()
			args := []string{"-target", up.URL, "-port", "0"}
			if remote {
				args = append(args, "-max-batch-requests", "2", "-project", "7", "-api", admin.URL)
			} else {
				args = append(args, "--batch-size", "2", "-out", dir)
			}
			services, err := parseServices(args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			rd, wr := io.Pipe()
			done := make(chan error, 1)
			go func() { err := run(ctx, services, wr, io.Discard); wr.CloseWithError(err); done <- err }()
			stop := sync.OnceFunc(func() {
				cancel()
				rd.Close()
				if err := <-done; err != nil {
					t.Error(err)
				}
			})
			defer stop()
			line, err := bufio.NewReader(rd).ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			address := strings.TrimPrefix(strings.TrimSpace(line), "Recording at ")
			check := func(want int) {
				t.Helper()
				if remote {
					mu.Lock()
					defer mu.Unlock()
					if len(store.saved) != want {
						t.Fatal("project size", len(store.saved), want)
					}
				} else {
					files, err := filepath.Glob(filepath.Join(dir, "*.json"))
					if err != nil || len(files) != want {
						t.Fatal(files, err, want)
					}
					for _, p := range files {
						body, err := os.ReadFile(p)
						if err != nil || !json.Valid(body) {
							t.Fatal(p, err)
						}
					}
				}
			}
			for i, path := range []string{"/a", "/b", "/b", "/c", "/d"} {
				resp, err := http.Get(address + path)
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(resp.Body)
				resp.Body.Close()
				if err != nil || string(body) != path || resp.Header.Get("X-SuperMock-Recording") != "accepted" {
					t.Fatal(resp.StatusCode, resp.Header, string(body), err)
				}
				check([]int{0, 2, 2, 3, 3}[i])
			}
			stop()
			check(4)
			mu.Lock()
			defer mu.Unlock()
			if remote && !slices.Equal(store.sizes, []int{2, 2, 1, 1, 1}) {
				t.Fatal(store.sizes)
			}
		})
	}
}

func TestRecorderBatchByteLimitsAndRetry(t *testing.T) {
	example := []byte(`{"name":"a"}`)
	limit := batchBytes(2, 2*len(example))
	var sent [][]byte
	b := recordingBatch{project: true, limits: batchLimits{bytes: limit}}
	offline := true
	b.sink = func(_ context.Context, _ string, data []byte) error {
		if offline {
			return errors.New("offline")
		}
		sent = append(sent, bytes.Clone(data))
		return nil
	}
	ctx := context.Background()
	if err := b.add(ctx, "a", example); err != nil {
		t.Fatal(err)
	}
	if err := b.add(ctx, "b", example); err == nil {
		t.Fatal("flush failure hidden")
	}
	if err := b.add(ctx, "c", example); err == nil || len(b.pending) != 2 {
		t.Fatal("failed group grew", err)
	}
	offline = false
	if err := b.add(ctx, "c", example); err != nil {
		t.Fatal(err)
	}
	large := []byte(fmt.Sprintf("%q", strings.Repeat("x", limit)))
	if err := b.add(ctx, "large", large); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 3 || len(sent[0]) != limit || !json.Valid(sent[0]) || !bytes.Equal(sent[1], example) || !bytes.Equal(sent[2], large) {
		t.Fatal(sent)
	}
}

func TestBatchLimitsInMany(t *testing.T) {
	cfg := writeManifest(t, "services: {a: {target: 'https://example.test', out: a}, b: {target: 'https://example.test', out: b}}")
	services, err := parseServices([]string{"many", "-config", cfg, "-max-batch-bytes", "1000", "-max-batch-requests", "3"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range services {
		if s.requests != 3 || s.bytes != 1000 {
			t.Fatal(s.batchLimits)
		}
	}
	for _, flag := range []string{"-max-batch-requests", "-max-batch-bytes"} {
		if _, err := parseServices([]string{"many", "-config", cfg, flag, "-1"}, io.Discard); err == nil {
			t.Fatal(flag)
		}
	}
}

func TestFailedFinalImportPreservesConcurrentCaptures(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(name, dir)
	}
	offline := errors.New("project unavailable")
	b := recordingBatch{project: true, limits: batchLimits{requests: 20}, sink: func(context.Context, string, []byte) error { return offline }}
	ctx := context.Background()
	var wg sync.WaitGroup
	const count = 12
	for i := range count {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := b.add(ctx, fmt.Sprint(i), []byte(fmt.Sprintf(`{"id":%d}`, i))); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	err := b.flush(ctx)
	files, globErr := filepath.Glob(filepath.Join(dir, "supermock-pending-*", "*.json"))
	if !errors.Is(err, offline) || globErr != nil || len(files) != count || !strings.Contains(err.Error(), filepath.Dir(files[0])) {
		t.Fatal(err, files, globErr)
	}
	seen := map[int]bool{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		var mapping struct{ ID int }
		if err != nil || json.Unmarshal(data, &mapping) != nil || mapping.ID < 0 || mapping.ID >= count || seen[mapping.ID] {
			t.Fatal(path, string(data), err)
		}
		seen[mapping.ID] = true
	}
}

func TestBatchSizeUnits(t *testing.T) {
	for raw, want := range map[string]int{"0": 0, "0010": 10, "42 B": 42, " 128 MB ": 128000000, "128MB": 128000000, "1GB": 1000000000, "4kb": 4000, "2KiB": 2048, "3 MiB": 3 << 20, "1 GiB": 1 << 30} {
		o, err := parseOptions([]string{"--out", "out", "--max-batch-bytes", raw, "https://example.org"}, io.Discard)
		if err != nil || o.bytes != want {
			t.Fatal(raw, o.bytes, err)
		}
	}
	for _, raw := range []string{"", "MB", "1.5MB", "1 k", "-1", "9223372036854775807 GiB", "123456789123456789123456789", "0 BB", "1 2 MB"} {
		if _, err := parseBatchSize(raw); err == nil {
			t.Fatal(raw)
		}
	}
}

func TestPartialBatchFailureRetriesOnlyUnacknowledgedCaptures(t *testing.T) {
	for _, kind := range []string{"individual", "project", "bundle"} {
		t.Run(kind, func(t *testing.T) {
			var names []string
			failed := false
			offline := errors.New("unavailable")
			b := recordingBatch{project: kind == "project", bundle: kind == "bundle"}
			b.sink = func(_ context.Context, name string, data []byte) error {
				if name == "" {
					return storage.ErrConflict
				}
				names = append(names, name)
				if name == "c" && !failed {
					failed = true
					return offline
				}
				if name == "a" {
					return storage.ErrConflict
				}
				return nil
			}
			ctx := context.Background()
			for i, name := range []string{"a", "b", "c", "d", "e"} {
				if err := b.add(ctx, name, []byte(strings.Repeat("1", i+1))); err != nil {
					t.Fatal(err)
				}
			}
			if err := b.flushLocked(ctx); !errors.Is(err, offline) || len(b.pending) != 3 || b.pending[0].name != "c" || b.payloadBytes != 12 {
				t.Fatal(err, b.pending, b.payloadBytes)
			}
			if err := b.flushLocked(ctx); err != nil || len(b.pending) != 0 || b.payloadBytes != 0 || !slices.Equal(names, []string{"a", "b", "c", "c", "d", "e"}) {
				t.Fatal(err, names, b.payloadBytes)
			}
		})
	}
}
func TestPartialBatchRecoveryExcludesSuccessfulCaptures(t *testing.T) {
	dir := t.TempDir()
	for _, key := range []string{"TMP", "TEMP", "TMPDIR"} {
		t.Setenv(key, dir)
	}
	b := recordingBatch{sink: func(_ context.Context, name string, _ []byte) error {
		if name == "second" {
			return errors.New("offline")
		}
		return nil
	}}
	ctx := context.Background()
	for _, name := range []string{"first", "second", "third"} {
		if err := b.add(ctx, name, []byte(name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.flush(ctx); err == nil {
		t.Fatal("expected recovery")
	}
	paths, err := filepath.Glob(filepath.Join(dir, "supermock-pending-*", "*.json"))
	if err != nil || len(paths) != 2 {
		t.Fatal(paths, err)
	}
	for i, want := range []string{"second", "third"} {
		data, err := os.ReadFile(paths[i])
		if err != nil || string(data) != want {
			t.Fatal(string(data), err)
		}
	}
}

func TestBatchSizeAlias(t *testing.T) {
	cfg := writeManifest(t, "services:\n  a: {out: a, target: 'https://example.org'}\n")
	t.Setenv("WMC_RECORD_MANY_MAX_BATCH_REQUESTS", "invalid")
	base := []string{"record-many", "--config", cfg}
	opts, err := parseServices(append(base, "--batch-size=7"), io.Discard)
	if err != nil || opts[0].requests != 7 {
		t.Fatal(opts, err)
	}
	for _, args := range [][]string{{"--batch-size=-1"}, {"--batch-size=1MB"}, {"--batch-size=3", "--max-batch-requests=4"}, {"--max-batch-requests=0", "--batch-size=1"}} {
		if _, err := parseServices(append(base, args...), io.Discard); err == nil {
			t.Fatal(args)
		}
	}
}
