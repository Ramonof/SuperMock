package rest

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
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

// Validate checks all callbacks of an extension-supplied mapping at reload.
func (p *PlaybackWebhooks) Validate(hooks []models.Webhook) error {
	if err := validateWebhooks(hooks, nil); err != nil {
		return err
	}
	for _, hook := range hooks {
		if err := p.validate(hook.URL); err != nil {
			return err
		}
	}
	return nil
}

// Prepare snapshots the filtered WireMock request and the selected CSV rows.
// The returned action is safe to run after the response or a concurrent reload.
func (p *PlaybackWebhooks) Prepare(hooks []models.Webhook, req *http.Request, body []byte, params map[string]string, cookies map[string][]string, rows string) func() {
	if p == nil || len(hooks) == 0 || req.Header.Get(webhookHop) == "1" {
		return nil
	}
	r := templateRenderer{request: newRequestMetadata(req, req.URL.Path), readBody: func() ([]byte, error) {
		if len(body) > 1<<20 {
			return nil, &http.MaxBytesError{Limit: 1 << 20}
		}
		return body, nil
	}}
	r.request.pathParameters = params
	if cookies != nil {
		r.request.cookies = cookies
	}
	if rows != "" {
		// Cell references, loops and collection helpers all use the same typed
		// table. Keep exact JSON numbers when reconstructing the selected rows.
		var entries []json.RawMessage
		if len(rows) > maxTemplateOutput || json.Unmarshal([]byte(rows), &entries) != nil {
			return nil
		}
		for _, entry := range entries {
			if r.rows.AppendJSONRow(entry) != nil {
				return nil
			}
		}
	}
	var batch webhookBatch
	p.dispatcher.prepareBatch(&batch, hooks, &r, 0, 0)
	return func() { p.dispatcher.dispatch(batch, 0, 0) }
}
