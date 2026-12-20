package rest

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"strings"

	"SuperStub/internal/runnerproxy"
)

// PlaybackWebhooks is shared by all services and reloads of one Runner session.
// Its permissions and queue belong to the process, never to a downloaded mapping.
type PlaybackWebhooks struct {
	dispatcher webhookDispatcher
	cancel     context.CancelFunc
}

func NewPlaybackWebhooks(origins runnerproxy.Origins) *PlaybackWebhooks {
	if len(origins) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &PlaybackWebhooks{
		dispatcher: webhookDispatcher{lifetime: ctx, allows: maps.Clone(origins).AllowsURL, slots: make(chan struct{}, 64), log: slog.Default()},
		cancel:     cancel,
	}
}

func (p *PlaybackWebhooks) Close() {
	if p != nil {
		p.cancel()
	}
}

func (p *PlaybackWebhooks) validate(raw string) error {
	if p == nil {
		return errors.New("webhook requires --allow-webhook-origin")
	}
	// Reject a static destination at load time even if the path is templated.
	// For a dynamic authority, dispatch checks the fully rendered URL.
	if strings.Contains(raw, "{{") {
		scheme, host, ok := strings.Cut(raw, "://")
		if !ok || strings.Contains(scheme, "{{") {
			return nil
		}
		if i := strings.IndexAny(host, "/?#"); i >= 0 {
			host = host[:i]
		}
		if strings.Contains(host, "{{") {
			return nil
		}
		raw = scheme + "://" + host
	}
	if !p.dispatcher.allows(raw) {
		return errors.New("invalid or unapproved webhook origin")
	}
	return nil
}
