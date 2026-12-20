package rest

import (
	"context"
	"errors"
	"maps"
	"sort"

	"SuperStub/internal/domain/models"
)

// A playback service publishes immutable snapshots. Writers work on a private
// copy so failed templates and canceled requests cannot leave partial updates.
type playbackValues struct {
	entries map[models.StateAddress]string
	size    int
}

func (s *playbackStore) stateSnapshot() playbackValues {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dynamic
}

func (s *playbackStore) ReadStateValues(ctx context.Context, _ int, addresses []models.StateAddress) (map[models.StateAddress]string, error) {
	snapshot := s.stateSnapshot()
	out := make(map[models.StateAddress]string, len(addresses))
	for _, addr := range addresses {
		if value, ok := snapshot.entries[addr]; ok {
			out[addr] = value
		}
	}
	return out, ctx.Err()
}

func (s *playbackStore) ReadDynamicState(ctx context.Context, _ int, name, key string) (*string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.stateSnapshot().Get(name, key)
}

func (s *playbackStore) ListDynamicState(ctx context.Context, _ int, name string, limit int) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.stateSnapshot().List(name, limit)
}

func (s *playbackStore) WithDynamicState(ctx context.Context, _ int, apply func(models.DynamicState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	next := playbackValues{entries: maps.Clone(s.dynamic.entries), size: s.dynamic.size}
	if next.entries == nil {
		next.entries = make(map[models.StateAddress]string)
	}
	if err := apply(&next); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.dynamic = next
	return nil
}

func (s playbackValues) Get(name, key string) (*string, error) {
	value, ok := s.entries[models.StateAddress{Context: name, Key: key}]
	if !ok {
		return nil, nil
	}
	return &value, nil
}

func (s playbackValues) List(name string, limit int) ([]string, error) {
	var keys []string
	for addr, value := range s.entries {
		if addr.Context != name {
			continue
		}
		limit -= len(value) + 1
		if limit < 0 || len(keys) >= 4096 {
			return nil, errors.New("state collection exceeds template limit")
		}
		keys = append(keys, addr.Key)
	}
	sort.Strings(keys)
	values := make([]string, len(keys))
	for i, key := range keys {
		values[i] = s.entries[models.StateAddress{Context: name, Key: key}]
	}
	return values, nil
}

func (s *playbackValues) Set(name, key, value string) error {
	addr := models.StateAddress{Context: name, Key: key}
	old, exists := s.entries[addr]
	size := s.size + len(value) - len(old)
	if !exists {
		size += len(name) + len(key)
	}
	if (!exists && len(s.entries) >= 10000) || size > 16<<20 {
		return errors.New("local state limit exceeded")
	}
	s.entries[addr] = value
	s.size = size
	return nil
}

func (s *playbackValues) Delete(name, key string) error {
	addr := models.StateAddress{Context: name, Key: key}
	if old, ok := s.entries[addr]; ok {
		s.size -= len(name) + len(key) + len(old)
		delete(s.entries, addr)
	}
	return nil
}

func (s *playbackValues) DeleteContext(name string) error {
	for addr := range s.entries {
		if addr.Context == name {
			if err := s.Delete(name, addr.Key); err != nil {
				return err
			}
		}
	}
	return nil
}
