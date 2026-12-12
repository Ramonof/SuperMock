package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"SuperStub/internal/services/rest"
	"github.com/gorilla/mux"
)

func TestForwardOnlyDeliversAnEventBeforeTheNextEvent(t *testing.T) {
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: http://%s/first\n\n", r.Host)
		w.(http.Flusher).Flush()
		select {
		case <-release:
			fmt.Fprint(w, "data: second\n\n")
		case <-r.Context().Done():
		}
	}))
	defer up.Close()
	o := options{target: rest.LocalRecordingTarget{URL: up.URL}, forwardOnly: true}
	h, _, err := o.handler(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(h)
	defer proxy.Close()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	client := &http.Client{Timeout: 4 * time.Second}
	response, err := client.Get(proxy.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	line, err := reader.ReadString('\n')
	if err != nil || line != "data: "+proxy.URL+"/first\n" {
		t.Fatal(line, err)
	}
	unblock()
	rest, err := io.ReadAll(reader)
	if err != nil || string(rest) != "\ndata: second\n\n" {
		t.Fatal(string(rest), err)
	}
}

func writeManifest(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "record.yaml")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMultiServiceRecordingAndDrain(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "session")
	store := &capturedStubs{}
	service := rest.New(nil, store, store, nil, nil)
	router := mux.NewRouter()
	router.HandleFunc("/api/v1/projects/{project_id}/wiremock", service.ImportWireMock)
	admin := httptest.NewServer(router)
	defer admin.Close()
	started, release := make(chan struct{}), make(chan struct{})
	one := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-release; w.Write([]byte("catalog")) }))
	defer one.Close()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	two := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("billing")) }))
	defer two.Close()
	config := writeManifest(t, fmt.Sprintf("api: %s\nservices:\n  catalog:\n    target: %s\n    out: catalog-files\n    port: 0\n  billing:\n    target: %s\n    project: 7\n    port: -1\n", admin.URL, one.URL, two.URL))
	services, err := parseServices([]string{"many", "-config", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ready, writer := io.Pipe()
	done := make(chan error, 1)
	go func() { err := run(ctx, services, writer, io.Discard); writer.CloseWithError(err); done <- err }()
	defer ready.Close()
	reader := bufio.NewReader(ready)
	urls := map[string]string{}
	for range services {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		name, address, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(line), "Recording "), " at ")
		if !ok {
			t.Fatal(line)
		}
		urls[name] = address
	}
	read := func(name string) (string, error) {
		resp, err := http.Get(urls[name] + "/order")
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, b)
		}
		return string(b), err
	}
	if got, err := read("billing"); err != nil || got != "billing" {
		t.Fatal(got, err)
	}
	pending := make(chan error, 1)
	go func() {
		v, err := read("catalog")
		if err == nil && v != "catalog" {
			err = fmt.Errorf("unexpected body %q", v)
		}
		pending <- err
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("request did not reach catalog")
	}
	cancel()
	for _, address := range urls {
		deadline := time.Now().Add(3 * time.Second)
		for {
			conn, err := net.DialTimeout("tcp4", strings.TrimPrefix(address, "http://"), 100*time.Millisecond)
			if err != nil {
				break
			}
			conn.Close()
			if time.Now().After(deadline) {
				t.Fatal("listener still open during shutdown", address)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	unblock()
	if err := <-pending; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(store.saved) != 1 || store.saved[0].ProjectId != 7 || store.saved[0].ResponseBody != "billing" {
		t.Fatal(store.saved)
	}
	dir := filepath.Join(filepath.Dir(config), "catalog-files")
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	b, err := os.ReadFile(filepath.Join(dir, files[0].Name()))
	if err != nil || !bytes.Contains(b, []byte(`"body":"catalog"`)) {
		t.Fatal(string(b), err)
	}
	for name := range urls {
		if _, err := read(name); err == nil {
			t.Fatal("still listening", name)
		}
	}
}

func TestMultiServiceStartupRollsBackListeners(t *testing.T) {
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	first := free.Addr().(*net.TCPAddr).Port
	held, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		free.Close()
		t.Fatal(err)
	}
	defer held.Close()
	free.Close()
	config := writeManifest(t, fmt.Sprintf("services:\n  a: {target: 'http://localhost', port: %d, out: a}\n  b: {target: 'http://localhost', port: %d, out: b}\n", first, held.Addr().(*net.TCPAddr).Port))
	services, err := parseServices([]string{"many", "-config", config}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run(context.Background(), services, &output, io.Discard); err == nil || output.Len() != 0 {
		t.Fatal(err, output.String())
	}
	reused, err := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(first))
	if err != nil {
		t.Fatal(err)
	}
	reused.Close()
}

func TestMultiServiceManifestValidation(t *testing.T) {
	for _, body := range []string{
		"services: {}", "services: {x: {target: 'https://x', port: 66666, out: x}}",
		"services: {x: {target: 'https://x', out: x, project: 1}}",
		"services: {x: {target: 'https://x', out: x, typo: true}}",
		"services: {x: {target: 'https://x', out: x}}\n---\n{}",
		"services:\n  x: {target: 'https://x', out: x, port: 8123}\n  y: {target: 'https://y', out: y, port: 8123}",
	} {
		if _, err := parseServices([]string{"many", "-config", writeManifest(t, body)}, io.Discard); err == nil {
			t.Fatal(body)
		}
	}
}

func TestIncludeServicesForwardsUnrecordedTraffic(t *testing.T) {
	request := bytes.Repeat([]byte{0, 255}, (1<<19)+1)
	reply := bytes.Repeat([]byte{0, 128}, (5<<19)+1)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			data, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(data, request) || r.Header.Get("Authorization") != "" {
				http.Error(w, "bad forwarding", 400)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(reply)))
			w.WriteHeader(202)
			w.Write(reply)
			return
		}
		w.Write([]byte("recorded"))
	}))
	defer up.Close()
	cfg := writeManifest(t, fmt.Sprintf("services:\n  selected: {target: '%s', out: mappings}\n  passthrough: {target: '%s', out: unused}\n  private: {target: '%s', project: 9}\n", up.URL, up.URL, up.URL))
	t.Setenv("SUPERMOCK_TOKEN", "")
	for _, list := range []string{"selected,typo", ",", "selected,"} {
		if _, err := parseServices([]string{"many", "-config", cfg, "-include-services", list}, io.Discard); err == nil {
			t.Fatal(list)
		}
	}
	services, err := parseServices([]string{"many", "-config", cfg, "-include-services", "selected"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() { err := run(ctx, services, writer, io.Discard); writer.CloseWithError(err); done <- err }()
	defer func() {
		cancel()
		reader.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	lines := bufio.NewReader(reader)
	urls := map[string]string{}
	for range services {
		line, err := lines.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		words := strings.Fields(line)
		if len(words) != 4 || (words[0] == "Recording") != (words[1] == "selected") {
			t.Fatal(line)
		}
		urls[words[1]] = words[3]
	}
	r, err := http.NewRequest("POST", urls["passthrough"]+"/stream", bytes.NewReader(request))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "never-forward")
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.StatusCode != 202 || res.ContentLength != int64(len(reply)) || res.Header.Get("X-SuperMock-Recording") != "forwarded" || !bytes.Equal(data, reply) {
		t.Fatal(res.StatusCode, res.ContentLength, err)
	}
	res, err = http.Get(urls["selected"] + "/record")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.Header.Get("X-SuperMock-Recording") != "created" {
		t.Fatal(res.Header)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg), "unused")); !os.IsNotExist(err) {
		t.Fatal("unused destination was opened", err)
	}
	files, err := os.ReadDir(filepath.Join(filepath.Dir(cfg), "mappings"))
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}
