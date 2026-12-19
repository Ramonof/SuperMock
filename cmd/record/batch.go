package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"SuperStub/internal/storage"
)

type batchLimits struct{ requests, bytes int }

func (b *batchLimits) flags(f *flag.FlagSet) {
	f.IntVar(&b.requests, "max-batch-requests", 0, "flush after this many recorded requests")
	f.Func("max-batch-bytes", "maximum encoded batch size in bytes or with a unit, e.g. 128 MB", func(raw string) error {
		size, err := parseBatchSize(raw)
		if err == nil {
			b.bytes = size
		}
		return err
	})
}

type capture struct {
	name string
	data []byte
}

type recordingBatch struct {
	bufferLimit  int
	mu           sync.Mutex
	limits       batchLimits
	sink         mappingSink
	project      bool
	bundle       bool
	pending      []capture
	payloadBytes int
}

const bundleStart = `{"mappings":[`
const bundleEnd = `]}`

func batchBytes(count, payload int) int {
	if count <= 1 {
		return payload
	}
	return payload + len(bundleStart) + count - 1 + len(bundleEnd)
}

func (b *recordingBatch) add(ctx context.Context, name string, data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bufferLimit > 0 && batchBytes(len(b.pending)+1, b.payloadBytes+len(data)) > b.bufferLimit {
		return errors.New("interactive recording exceeds 20 MiB; stop recording and choose a service")
	}
	maxBytes := b.limits.bytes
	if b.project {
		const importLimit = 5 << 20
		if len(data) > importLimit {
			return errors.New("single mapping exceeds the project import limit of 5 MiB")
		}
		if maxBytes == 0 || maxBytes > importLimit {
			maxBytes = importLimit
		}
	}
	count := len(b.pending)
	// A previous flush may have failed. Retry before accepting another entry
	// that would put the pending group over either limit.
	if count > 0 && (b.limits.requests > 0 && count >= b.limits.requests ||
		maxBytes > 0 && batchBytes(count+1, b.payloadBytes+len(data)) > maxBytes) {
		if err := b.flushLocked(ctx); err != nil {
			return err
		}
	}
	b.pending = append(b.pending, capture{name, data})
	b.payloadBytes += len(data)
	count = len(b.pending)
	if b.limits.requests > 0 && count >= b.limits.requests || maxBytes > 0 && batchBytes(count, b.payloadBytes) >= maxBytes {
		return b.flushLocked(ctx)
	}
	return nil
}

func (b *recordingBatch) flush(ctx context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	err := b.flushLocked(ctx)
	if err == nil {
		return nil
	}
	dir, recoveryErr := os.MkdirTemp("", "supermock-pending-*")
	if recoveryErr != nil {
		return errors.Join(err, fmt.Errorf("create recovery directory: %w", recoveryErr))
	}
	for i, entry := range b.pending {
		path := filepath.Join(dir, fmt.Sprintf("%06d.json", i+1))
		if recoveryErr := os.WriteFile(path, entry.data, 0600); recoveryErr != nil {
			return errors.Join(err, fmt.Errorf("write recovery mapping %s: %w", path, recoveryErr))
		}
	}
	return fmt.Errorf("%w; pending mappings saved in %s", err, dir)
}

func (b *recordingBatch) flushLocked(ctx context.Context) error {
	if len(b.pending) == 0 {
		return nil
	}
	if b.project || b.bundle {
		if err := b.upload(ctx, b.pending); err != nil {
			return err
		}
	} else {
		for _, entry := range b.pending {
			if err := b.sink(ctx, entry.name, entry.data); err != nil && !errors.Is(err, storage.ErrConflict) {
				return err
			}
		}
	}
	b.pending = nil
	b.payloadBytes = 0
	return nil
}

// Project imports and local bundle updates are atomic. Split conflicting groups so new
// mappings are still imported and the earliest existing capture wins.
func (b *recordingBatch) upload(ctx context.Context, group []capture) error {
	if len(group) == 1 {
		err := b.sink(ctx, group[0].name, group[0].data)
		if errors.Is(err, storage.ErrConflict) {
			return nil
		}
		return err
	}
	var bundle bytes.Buffer
	bundle.WriteString(bundleStart)
	for i, entry := range group {
		if i > 0 {
			bundle.WriteByte(',')
		}
		bundle.Write(entry.data)
	}
	bundle.WriteString(bundleEnd)
	err := b.sink(ctx, "", bundle.Bytes())
	if !errors.Is(err, storage.ErrConflict) {
		return err
	}
	middle := len(group) / 2
	if err := b.upload(ctx, group[:middle]); err != nil {
		return err
	}
	return b.upload(ctx, group[middle:])
}

func parseBatchSize(raw string) (int, error) {
	raw = strings.TrimSpace(raw)
	i := 0
	for i < len(raw) && raw[i] >= '0' && raw[i] <= '9' {
		i++
	}
	unit := strings.ToUpper(strings.TrimSpace(raw[i:]))
	scales := map[string]int64{"": 1, "B": 1, "KB": 1000, "MB": 1000000, "GB": 1000000000, "KIB": 1 << 10, "MIB": 1 << 20, "GIB": 1 << 30}
	scale, ok := scales[unit]
	value, err := strconv.ParseInt(raw[:i], 10, 64)
	if !ok || err != nil || value > math.MaxInt/scale {
		return 0, errors.New("expected a nonnegative integer with optional B, KB, MB, GB, KiB, MiB or GiB")
	}
	return int(value * scale), nil
}
