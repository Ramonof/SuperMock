package runnerext

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

func TestLoaderFileBatchProtocol(t *testing.T) {
	const replies = `~[{"name":"static","templated":true,"literal":true}]
{"status":200}
~[{"name":"missing"}]
{"error":"IllegalArgumentException"}
{"status":200}
`
	input := new(loaderInput)
	e := &Engine{gate: make(chan struct{}, 1), input: input, output: bufio.NewScanner(strings.NewReader(replies))}
	bundle := []byte(`{"mappings":[]}`)
	missing := errors.New("missing loader file")
	opts := SnapshotOptions{LoaderFiles: func(refs []FileRequest) ([]map[string][]byte, error) {
		if len(refs) != 1 {
			t.Fatal(refs)
		}
		if refs[0].Name == "missing" {
			return nil, missing
		}
		if refs[0] != (FileRequest{Name: "static", Templated: true, Literal: true}) {
			t.Fatal(refs)
		}
		return []map[string][]byte{{"static": {0, 255}}}, nil
	}}
	if err := e.LoadSnapshot(t.Context(), bundle, opts); err != nil || input.String() != "L[]\n"+`{"sets":[{"static":"AP8="}]}`+"\n" {
		t.Fatal(input.String(), err)
	}
	if err := e.LoadSnapshot(t.Context(), bundle, opts); !errors.Is(err, missing) || !strings.HasSuffix(input.String(), "invalid\n") {
		t.Fatal(input.String(), err)
	}
	// A failure consumes the worker's reply, leaving the next exchange aligned.
	if err := e.Load(t.Context(), bundle); err != nil {
		t.Fatal(err)
	}
}

func TestLoaderFileBatchLimits(t *testing.T) {
	calls := 0
	resolve := func(refs []FileRequest) ([]map[string][]byte, error) {
		calls++
		return make([]map[string][]byte, len(refs)), nil
	}
	for _, raw := range []string{"null", "[]", "[", "[" + strings.Repeat("{},", 4096) + "{}]"} {
		load := pendingLoad{loaderFiles: resolve}
		if _, err := load.resolveFiles([]byte(raw)); err == nil {
			t.Errorf("accepted %d bytes", len(raw))
		}
	}
	if calls != 0 {
		t.Fatal("unexpected file lookups", calls)
	}
	load := pendingLoad{loaderFiles: resolve}
	refs := []byte(`[{"name":"example"}]`)
	if _, err := load.resolveFiles(refs); err != nil {
		t.Fatal(err)
	}
	if _, err := load.resolveFiles(refs); err == nil || calls != 1 {
		t.Fatal("duplicate file batch", err, calls)
	}
}
