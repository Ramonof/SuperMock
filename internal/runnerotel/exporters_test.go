package runnerotel

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"
)

func TestFlushDeadlineAndIndependentSignals(t *testing.T) {
	release, flushed := make(chan struct{}), make(chan struct{})
	defer close(release)
	p := &Provider{shutdown: []func(context.Context) error{
		func(context.Context) error { <-release; return nil },
		func(context.Context) error { close(flushed); return nil },
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.flush(ctx) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown blocked by a stalled exporter")
	}
	select {
	case <-flushed:
	case <-time.After(time.Second):
		t.Fatal("second signal not flushed")
	}
}

type testExporter struct{ stopped bool }

func (e *testExporter) Shutdown(context.Context) error { e.stopped = true; return nil }

func TestPartialExporterCleanup(t *testing.T) {
	first := new(testExporter)
	bad := errors.New("second exporter")
	_, err := buildExporters(context.Background(), io.Discard, []destination{{kind: "first"}, {kind: "second"}}, func(d destination, _ context.Context, _ io.Writer) (*testExporter, error) {
		if d.kind == "first" {
			return first, nil
		}
		return nil, bad
	})
	if !errors.Is(err, bad) || !first.stopped {
		t.Fatal(err, first.stopped)
	}
}
