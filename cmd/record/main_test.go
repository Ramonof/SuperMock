package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/services/rest"
	"SuperStub/internal/storage"
	"github.com/gorilla/mux"
)

type capturedStubs struct{ saved []models.RestStub }

func TestRecorderNonInteractiveSignal(t *testing.T) {
	if os.Getenv("SUPERMOCK_RECORD_TEST_CHILD") == "1" {
		offset := slices.Index(os.Args, "--")
		if offset < 0 {
			t.Fatal("missing recorder arguments")
		}
		os.Args = append([]string{"record"}, os.Args[offset+1:]...)
		main()
		return
	}
	if runtime.GOOS == "windows" {
		t.Skip("SIGTERM is a POSIX signal")
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }))
	defer up.Close()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecorderNonInteractiveSignal$", "--", "-target", up.URL, "-port", "0", "-out", dir, "-max-batch-requests", "10")
	cmd.Env = append(os.Environ(), "SUPERMOCK_RECORD_TEST_CHILD=1")
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	response, err := http.Get(strings.TrimPrefix(strings.TrimSpace(line), "Recording at ") + "/signal")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		t.Fatal(response.StatusCode)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatal("unexpected flush before SIGTERM", files, err)
	}
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func (s *capturedStubs) SaveStub(_ context.Context, stub models.RestStub) (models.RestStub, error) {
	s.saved = append(s.saved, stub)
	return stub, nil
}
func (s *capturedStubs) SaveStubs(_ context.Context, stubs []models.RestStub) error {
	if len(s.saved) > 0 {
		return storage.ErrConflict
	}
	s.saved = append(s.saved, stubs...)
	return nil
}
func (s *capturedStubs) Stub(context.Context, string, string) (models.RestStub, error) {
	return models.RestStub{}, errors.New("unexpected single read")
}
func (s *capturedStubs) Stubs(context.Context, string) ([]models.RestStub, error) {
	return s.saved, nil
}

func startTestRecorder(t *testing.T, args []string) (string, context.CancelFunc) {
	t.Helper()
	o, err := parseOptions(args, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready, message := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := run(ctx, []options{o}, message, io.Discard)
		message.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		cancel()
		ready.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Error("recorder did not stop")
		}
	})
	line, err := bufio.NewReader(ready).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	address, ok := strings.CutPrefix(strings.TrimSpace(line), "Recording at ")
	if !ok {
		t.Fatal(line)
	}
	return address, cancel
}

func TestLocalRecorderSavesImportableMappings(t *testing.T) {
	for _, destination := range []string{"directory", "project"} {
		t.Run(destination, func(t *testing.T) {
			t.Setenv("SUPERMOCK_TOKEN", "test-management-only")
			store := &capturedStubs{}
			service := rest.New(nil, store, store, nil, nil)
			importer := mux.NewRouter()
			importer.HandleFunc("/api/v1/projects/{project_id}/wiremock", func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer test-management-only" {
					http.Error(w, "unauthorized", 401)
					return
				}
				service.ImportWireMock(w, r)
			}).Methods("POST")
			admin := httptest.NewServer(importer)
			defer admin.Close()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "" || r.URL.RequestURI() != "/v2/items%2Fone?x=2&x=1" {
					http.Error(w, "unexpected request", 400)
					return
				}
				w.Header().Set("X-Receipt", "123")
				w.WriteHeader(201)
				w.Write([]byte{0, 255})
			}))
			defer upstream.Close()
			dir := t.TempDir()
			args := []string{"-target", upstream.URL + "/v2", "-port", "0"}
			if destination == "directory" {
				args = append(args, "-out", dir)
			} else {
				args = append(args, "-api", admin.URL, "-project", "7")
			}
			proxy, stop := startTestRecorder(t, args)
			path := "/items%2Fone?x=2&x=1"
			for _, want := range []string{"created", "conflict"} {
				r, err := http.Post(proxy+path, "application/json", strings.NewReader(`{"order":2}`))
				if err != nil {
					t.Fatal(err)
				}
				body, err := io.ReadAll(r.Body)
				r.Body.Close()
				if err != nil || r.StatusCode != 201 || !bytes.Equal(body, []byte{0, 255}) || r.Header.Get("X-SuperMock-Recording") != want {
					t.Fatal(r.StatusCode, string(body), r.Header, err)
				}
			}
			stop()
			upstream.Close()
			if destination == "directory" {
				files, err := os.ReadDir(dir)
				if err != nil || len(files) != 1 || filepath.Ext(files[0].Name()) != ".json" {
					t.Fatal(files, err)
				}
				b, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequest("POST", "/api/v1/projects/7/wiremock", bytes.NewReader(b))
				req.Header.Set("Authorization", "Bearer test-management-only")
				w := httptest.NewRecorder()
				importer.ServeHTTP(w, req)
				if w.Code != 200 {
					t.Fatal(w.Code, w.Body.String())
				}
			}
			w := httptest.NewRecorder()
			service.ServeStub(w, httptest.NewRequest("POST", "/projects/7"+path, strings.NewReader(`{ "order":2.0 }`)))
			if w.Code != 201 || w.Header().Get("X-Receipt") != "123" || !bytes.Equal(w.Body.Bytes(), []byte{0, 255}) {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestConcurrentFileCapturesPublishOneMapping(t *testing.T) {
	dir := t.TempDir()
	const count = 8
	var wg sync.WaitGroup
	results := make(chan error, count)
	for i := range count {
		wg.Add(1)
		go func() { defer wg.Done(); b, _ := json.Marshal(i); results <- saveFile(dir, "same", b) }()
	}
	wg.Wait()
	close(results)
	created := 0
	for err := range results {
		if err == nil {
			created++
		} else if !errors.Is(err, storage.ErrConflict) {
			t.Fatal(err)
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || created != 1 {
		t.Fatal(created, files, err)
	}
}

func TestRecorderRejectsAmbiguousDestinationsAndFailedUploads(t *testing.T) {
	for _, args := range [][]string{
		{}, {"-project", "7", "-out", "elsewhere"}, {"-api", "https://example.test", "-out", "local"},
		{"-project", "-1"}, {"-port", "65536", "-project", "1"},
	} {
		if _, err := parseOptions(append([]string{"-target", "https://upstream.test"}, args...), io.Discard); err == nil {
			t.Fatal(args)
		}
	}
	t.Setenv("SUPERMOCK_TOKEN", "test")
	next := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed management redirect") }))
	defer next.Close()
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, next.URL, 307) }))
	defer admin.Close()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("value")) }))
	defer up.Close()
	proxy, _ := startTestRecorder(t, []string{"-target", up.URL, "-project", "1", "-api", admin.URL, "-port", "0"})
	res, err := http.Get(proxy + "/value")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 500 || res.Header.Get("X-SuperMock-Recording") != "" {
		t.Fatal(res.StatusCode, res.Header)
	}
}
