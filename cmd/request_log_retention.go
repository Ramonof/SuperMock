package app

import (
	"context"
	"log/slog"
	"time"
)

type requestLogPruner interface {
	PruneRestRequestLogs(context.Context, int) (int64, error)
}

func startRequestLogRetention(pruner requestLogPruner, retentionDays int, logger *slog.Logger) func() {
	if retentionDays == 0 {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			runRequestLogRetention(ctx, pruner, retentionDays, logger)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); <-done }
}

func runRequestLogRetention(ctx context.Context, pruner requestLogPruner, retentionDays int, logger *slog.Logger) {
	jobCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	deleted, err := pruner.PruneRestRequestLogs(jobCtx, retentionDays)
	if err != nil && ctx.Err() == nil {
		logger.Error("request log retention sweep failed", "error", err)
		return
	}
	if deleted > 0 {
		logger.Info("expired request logs removed", "deleted", deleted, "retention_days", retentionDays)
	}
}
