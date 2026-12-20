package rest

import (
	"SuperStub/internal/domain/models"
	"context"
	"errors"
	"fmt"
	"github.com/lib/pq"
	"net/http/httptest"
	"testing"
)

func TestJournalRetriesOnlyRolledBackWrites(t *testing.T) {
	for _, tc := range []struct {
		name     string
		failure  error
		attempts int
	}{
		{"disconnect", errors.New("connection lost"), 1},
		{"constraint", &pq.Error{Code: "23505"}, 1},
		{"deadlock", fmt.Errorf("write: %w", &pq.Error{Code: "40P01"}), 3},
		{"serialization", &pq.Error{Code: "40001"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			calls := 0
			err := persistJournal(ctx, 7, func(ctx context.Context) error {
				calls++
				if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
					t.Fatal("write context must be live and bounded")
				}
				if calls == 3 {
					return nil
				}
				return tc.failure
			})
			if calls != tc.attempts || (tc.attempts == 1 && err != tc.failure) || (tc.attempts == 3 && err != nil) {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
		})
	}
}

type deferredExchangeStore struct {
	testStore
	saved bool
}

func (s *deferredExchangeStore) RecordHTTPExchange(ctx context.Context, entry models.RestRequestLog, reply *models.JournalResponse) error {
	_, bounded := ctx.Deadline()
	s.saved = bounded && ctx.Err() == nil && reply != nil && entry.Status == 404
	return nil
}

func TestJournalDeferredMissOutlivesRequest(t *testing.T) {
	store := &deferredExchangeStore{}
	out := &journalWriter{ResponseWriter: httptest.NewRecorder(), enabled: true}
	logger := capturedJournalLogger{store, journalCapture{output: out, recordResponses: true}}
	ctx, cancel := context.WithCancel(context.Background())
	err := logger.RecordRestRequest(ctx, models.RestRequestLog{Status: 404})
	cancel()
	if err != nil || out.pending == nil || store.saved {
		t.Fatalf("expected a deferred write, got %v", err)
	}
	out.WriteHeader(404)
	if err := out.pending(); err != nil || !store.saved {
		t.Fatalf("failed to persist deferred 404: %v", err)
	}
}
