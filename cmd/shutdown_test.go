package app

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"google.golang.org/grpc"
)

type testCloser struct {
	closed bool
	err    error
}

func (c *testCloser) Close() error { c.closed = true; return c.err }

func TestShutdownServicesClosesStorage(t *testing.T) {
	storage := &testCloser{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := shutdownServices(ctx, &http.Server{}, grpc.NewServer(), storage); err != nil {
		t.Fatalf("shutdownServices: %v", err)
	}
	if !storage.closed {
		t.Fatal("storage was not closed")
	}
}

func TestShutdownServicesClosesStorageWhenContextExpired(t *testing.T) {
	storage := &testCloser{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_ = shutdownServices(ctx, &http.Server{}, grpc.NewServer(), storage)
	if !storage.closed {
		t.Fatal("storage was not closed after timeout")
	}
}

func TestShutdownReportsStorageError(t *testing.T) {
	failure := errors.New("storage close failed")
	err := shutdownServices(context.Background(), &http.Server{}, grpc.NewServer(), &testCloser{err: failure})
	if !errors.Is(err, failure) {
		t.Fatalf("lost storage error: %v", err)
	}
}
func TestUnknownEnvironmentHasLogger(t *testing.T) {
	if setupLogger("staging") == nil {
		t.Fatal("missing fallback logger")
	}
}
