package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"SuperStub/internal/storage"
	"github.com/google/uuid"
)

func TestProjectRecordingPolicyDestinations(t *testing.T) {
	cfg := writeManifest(t, "services:\n  api: {target: 'https://example.org', project: 7}\n")
	rules := writeManifest(t, "import: {duplicatePolicy: overwrite}\n")
	for _, args := range [][]string{
		{"https://example.org", "--project=7"},
		{"https://example.org", "--to=cloud:7"},
		{"many", "--config", cfg},
	} {
		opts, err := parseServices(append(args, "--import-config-file", rules), io.Discard)
		if err != nil || len(opts) != 1 || opts[0].policy != overwriteDuplicates || opts[0].project != 7 {
			t.Fatal(opts, err)
		}
	}
	grpc := writeManifest(t, "services:\n  api: {type: grpc, descriptor: grpc.dsc, target: 'https://example.org', project: 7}\n")
	if _, err := parseServices([]string{"many", "--config", grpc, "--import-config-file", rules}, io.Discard); err == nil || !strings.Contains(err.Error(), "duplicatePolicy") {
		t.Fatal(err)
	}
}

func TestRemoteRecordingPolicySessionAndConflict(t *testing.T) {
	t.Setenv("SUPERMOCK_TOKEN", "project-token")
	var requests atomic.Int32
	sessions := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/v1/projects/7/wiremock/recordings" || r.Header.Get("Authorization") != "Bearer project-token" {
			t.Error(r.Method, r.URL.Path)
		}
		q := r.URL.Query()
		switch q.Get("duplicatePolicy") {
		case "create_scenarios":
			sessions <- q.Get("session")
			fmt.Fprint(w, `{"changed":2}`)
		case "overwrite":
			w.WriteHeader(409)
		case "ignore":
			fmt.Fprint(w, `{"changed":0}`)
		case "create_new":
			fmt.Fprint(w, `{"imported":1}`)
		default:
			t.Error(q)
		}
	}))
	defer server.Close()
	open := func(policy duplicatePolicy) mappingSink {
		save, err := (options{api: server.URL, project: 7, policy: policy}).sink()
		if err != nil {
			t.Fatal(err)
		}
		return save
	}
	ctx := context.Background()
	data := []byte(`{"name":"one"}`)
	save := open(createScenarios)
	for _, send := range []mappingSink{save, save, open(createScenarios)} {
		if err := send(ctx, "one", data); err != nil {
			t.Fatal(err)
		}
	}
	if len(sessions) != 3 {
		t.Fatalf("received %d sessions", len(sessions))
	}
	a, b, c := <-sessions, <-sessions, <-sessions
	if uuid.Validate(a) != nil || uuid.Validate(c) != nil || a != b || b == c {
		t.Fatal(a, b, c)
	}
	batch := recordingBatch{project: true, sink: open(overwriteDuplicates), limits: batchLimits{requests: 2}}
	if err := batch.add(ctx, "one", data); err != nil {
		t.Fatal(err)
	}
	if err := batch.add(ctx, "two", data); err == nil || !strings.Contains(err.Error(), "409") || len(batch.pending) != 2 || requests.Load() != 4 {
		t.Fatal("batch split or lost", err, requests.Load())
	}
	if err := open(ignoreDuplicates)(ctx, "one", data); !errors.Is(err, storage.ErrConflict) {
		t.Fatal(err)
	}
	if err := open(createNewDuplicates)(ctx, "one", data); err == nil {
		t.Fatal("accepted wrong API response")
	}
}
