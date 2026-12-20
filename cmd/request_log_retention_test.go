package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
)

type retentionRecorder struct {
	days    int
	deleted int64
	err     error
}

func (r *retentionRecorder) PruneRestRequestLogs(_ context.Context, days int) (int64, error) {
	r.days = days
	return r.deleted, r.err
}

func TestRequestLogRetentionSweepUsesConfiguredRetention(t *testing.T) {
	pruner := &retentionRecorder{deleted: 3}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runRequestLogRetention(context.Background(), pruner, 45, logger)
	if pruner.days != 45 {
		t.Fatalf("retention days=%d, want 45", pruner.days)
	}
}

func TestRequestLogRetentionSweepReportsFailureWithoutPanicking(t *testing.T) {
	pruner := &retentionRecorder{err: errors.New("db unavailable")}
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	runRequestLogRetention(context.Background(), pruner, 30, logger)
	if !strings.Contains(output.String(), "db unavailable") {
		t.Fatal(output.String())
	}
}

func TestRequestLogRetentionDisabledByDefault(t *testing.T) {
	pruner := &retentionRecorder{}
	stop := startRequestLogRetention(pruner, 0, slog.Default())
	stop()
	if pruner.days != 0 {
		t.Fatal("unexpected automatic sweep")
	}
}

type blockingPruner struct{ started, finished chan struct{} }

func (p blockingPruner) PruneRestRequestLogs(ctx context.Context, days int) (int64, error) {
	close(p.started)
	<-ctx.Done()
	close(p.finished)
	return 0, ctx.Err()
}
func TestStopRequestLogRetentionWaitsForSweep(t *testing.T) {
	pruner := blockingPruner{make(chan struct{}), make(chan struct{})}
	stop := startRequestLogRetention(pruner, 30, slog.Default())
	<-pruner.started
	stop()
	select {
	case <-pruner.finished:
	default:
		t.Fatal("sweep still running")
	}
}
