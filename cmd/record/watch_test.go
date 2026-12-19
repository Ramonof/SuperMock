package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDocumentWatchStableEditsAndRemoteConflict(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	for _, graphql := range []bool{false, true} {
		var mu sync.Mutex
		remote := "initial"
		writes := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if r.Method == "GET" {
				cfg := map[string]any{"document": remote, "federated": true, "mode": "soft", "revision": "12", "enabled": true, "validateResponses": true}
				json.NewEncoder(w).Encode(cfg)
				return
			}
			writes++
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			if string(body) == "invalid" {
				w.WriteHeader(400)
				return
			}
			remote = string(body)
			w.WriteHeader(204)
		}))
		client, err := newAdminClient(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		doc := apiDocument{path: "/test", graphql: graphql}
		file := filepath.Join(t.TempDir(), "document")
		state := documentWatch{file: file, saved: []byte("initial")}
		var log bytes.Buffer
		tick := func(data string, want int) {
			t.Helper()
			if err := os.WriteFile(file, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			if err := state.check(context.Background(), client, doc, &log); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if writes != want {
				t.Fatal(data, writes, want)
			}
		}
		tick("initial", 0)
		tick("temp", 0)
		tick("", 0)
		tick("next", 0)
		if err := os.Rename(file, file+".old"); err != nil {
			t.Fatal(err)
		}
		if err := state.check(context.Background(), client, doc, &log); err != nil {
			t.Fatal(err)
		}
		tick("next", 0)
		tick("next", 1)
		tick("next", 1)
		tick("invalid", 1)
		tick("invalid", 2)
		tick("invalid", 2)
		tick("invalid", 2)
		tick("fixed", 2)
		tick("fixed", 3)
		if strings.Count(log.String(), "rejected") != 1 || string(state.saved) != "fixed" {
			t.Fatal(log.String())
		}
		mu.Lock()
		remote = "from another user"
		mu.Unlock()
		tick("local", 3)
		if err := state.check(context.Background(), client, doc, &log); !errors.Is(err, errRemoteDocumentChanged) {
			t.Fatal(err)
		}
		server.Close()
		if writes != 3 || remote != "from another user" {
			t.Fatal("conflict overwritten")
		}
	}
}

func TestDocumentWatchFlagsAndShutdown(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "test")
	for _, arg := range []string{"--watch", "-w"} {
		err := documentCommand(context.Background(), []string{"graphql", "push", "1", arg}, nil, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "requires --file") {
			t.Fatal(err)
		}
	}
	initial := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			initial <- struct{}{}
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	file := filepath.Join(t.TempDir(), "schema.graphql")
	if err := os.WriteFile(file, []byte("type Query { hello: String }"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- documentCommand(ctx, []string{"graphql", "push", "1", "-w", "-f", file, "--api", server.URL}, nil, io.Discard, watchReady{cancel})
	}()
	select {
	case err := <-done:
		if err != nil || !errors.Is(ctx.Err(), context.Canceled) || len(initial) != 1 {
			t.Fatal("watch did not upload before shutdown", err, ctx.Err())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watch did not stop")
	}
}

type watchReady struct{ cancel context.CancelFunc }

func (w watchReady) Write(data []byte) (int, error) {
	if bytes.Contains(data, []byte("Watching")) {
		w.cancel()
	}
	return len(data), nil
}
