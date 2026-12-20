package rest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
	"golang.org/x/net/http/httpguts"
)

const webhookHop = "X-Supermock-Webhook-Hop"

type webhookDispatcher struct {
	history  webhookHistory
	lifetime context.Context
	allows   func(string) bool
	slots    chan struct{}
	log      *slog.Logger
}

type webhookHistory interface {
	UpdateWebhookEvent(context.Context, int, string, int, models.WebhookEvent) error
}

type webhookBatch struct {
	trace      string
	events     models.WebhookEvents
	deliveries []webhookDelivery
}

type webhookJournal struct {
	requestLogger
	batch *webhookBatch
}

func (b *webhookBatch) journal(logger requestLogger) requestLogger {
	if len(b.events) == 0 {
		return logger
	}
	return webhookJournal{logger, b}
}

func (l webhookJournal) RecordRestRequest(ctx context.Context, entry models.RestRequestLog) error {
	entry.WebhookTrace = &l.batch.trace
	entry.WebhookEvents = l.batch.events
	return l.requestLogger.RecordRestRequest(ctx, entry)
}

type webhookDelivery struct {
	capture *models.JournalSettings
	message *models.WebhookMessage
	request *http.Request
	delay   time.Duration
	index   int
}

func newWebhookDispatcher(log *slog.Logger, provider StubProvider) webhookDispatcher {
	if log == nil {
		log = slog.Default()
	}
	history, _ := provider.(webhookHistory)
	origins := configuredOrigins(os.Getenv("SUPERMOCK_WEBHOOK_ORIGINS"))
	allowed := func(raw string) bool {
		u, ok := webhookURL(raw)
		return ok && origins[recordingOrigin(u)]
	}
	return webhookDispatcher{lifetime: context.Background(), allows: allowed, slots: make(chan struct{}, 64), log: log, history: history}
}

func webhookURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" || strings.Contains(u.Path, "\\") {
		return nil, false
	}
	return u, true
}

func validateWebhooks(hooks []models.Webhook, variables map[string]boundVariable) error {
	if len(hooks) > 16 {
		return errors.New("at most 16 webhooks per stub")
	}
	for _, hook := range hooks {
		if !strings.Contains(hook.Method, "{{") && !validHTTPMethod(hook.Method) {
			return errors.New("invalid webhook method")
		}
		if hook.URL == "" || len(hook.URL) > 8192 {
			return errors.New("invalid webhook URL")
		}
		if !strings.Contains(hook.URL, "{{") {
			if _, ok := webhookURL(hook.URL); !ok {
				return errors.New("expected an HTTP(S) webhook URL without credentials or fragment")
			}
		}
		if err := hook.Delay.Validate(); err != nil {
			return err
		}
		if len(hook.Body) > 256<<10 || len(hook.Headers) > 64 {
			return errors.New("webhook body or headers exceed limit")
		}
		fields := []string{hook.Method, hook.URL, hook.Body}
		seen := map[string]bool{}
		for name, value := range hook.Headers {
			key := http.CanonicalHeaderKey(name)
			if !httpguts.ValidHeaderFieldName(name) || seen[key] || !httpguts.ValidHeaderFieldValue(value) {
				return errors.New("invalid or duplicate webhook header")
			}
			switch key {
			case "Host", "Connection", "Keep-Alive", "Content-Length", "Transfer-Encoding", "Trailer", "Te", "Upgrade", "Proxy-Authorization", "Proxy-Connection", webhookHop:
				return errors.New("reserved webhook header")
			}
			seen[key] = true
			fields = append(fields, value)
		}
		for _, field := range fields {
			if _, err := compileTemplate(field, false, variables); err != nil {
				return err
			}
		}
	}
	return nil
}

func validHTTPMethod(method string) bool {
	switch method {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		return true
	default:
		return false
	}
}

func (d *webhookDispatcher) prepare(hook models.Webhook, source *templateRenderer) (webhookDelivery, error) {
	var delivery webhookDelivery
	r := *source
	r.plainText = true
	raw, err := r.render(hook.URL, 8192)
	u, ok := webhookURL(raw)
	if err != nil || !ok || !d.allows(raw) {
		return delivery, errors.New("invalid or unconfigured webhook origin")
	}
	body, err := r.render(hook.Body, 256<<10)
	if err != nil {
		return delivery, errors.New("could not render webhook body")
	}
	method, err := r.render(hook.Method, 16)
	if err != nil || !validHTTPMethod(method) {
		return delivery, errors.New("invalid rendered webhook method")
	}
	req, err := http.NewRequestWithContext(d.lifetime, method, u.String(), strings.NewReader(body))
	if err != nil {
		return delivery, errors.New("invalid webhook request")
	}
	remaining := 64 << 10
	for key, field := range hook.Headers {
		value, err := r.render(field, remaining-len(key))
		if err != nil || !httpguts.ValidHeaderFieldValue(value) {
			return delivery, errors.New("invalid rendered webhook header")
		}
		remaining -= len(key) + len(value)
		req.Header.Set(key, value)
	}
	req.Header.Set(webhookHop, "1")
	if incoming := source.request.request; incoming != nil {
		data, _ := incoming.Context().Value(journalCaptureKey{}).(journalCapture)
		if data.webhook != nil {
			delivery.capture = data.webhook
			msg := captureWebhookMessage(req.Header, strings.NewReader(body), *data.webhook)
			if data.webhook.RecordURL {
				msg.URL = req.URL.String()
			}
			delivery.message = &msg
		}
	}
	delivery.request = req
	delivery.delay = time.Duration(hook.Delay.SampleMilliseconds()) * time.Millisecond
	return delivery, nil
}

func (d *webhookDispatcher) event(requestID string, project, stub, index int, result string, status int) {
	d.log.Info("webhook", "request_id", requestID, "project", project, "stub", stub, "index", index, "result", result, "status", status)
}

func (d *webhookDispatcher) persist(project int, trace string, index int, event models.WebhookEvent) {
	if d.history == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := d.history.UpdateWebhookEvent(ctx, project, trace, index, event); err != nil {
		d.log.Error("could not persist webhook event", "project", project, "request_id", trace, "index", index)
	}
}

func (d *webhookDispatcher) dispatch(batch webhookBatch, project, stub int) {
	trace := batch.trace
	for _, item := range batch.deliveries {
		event := batch.events[item.index]
		select {
		case d.slots <- struct{}{}:
			go func(item webhookDelivery, event models.WebhookEvent) {
				defer func() { <-d.slots }()
				if item.delay > 0 {
					select {
					case <-d.lifetime.Done():
						return
					case <-time.After(item.delay):
					}
				}
				if d.lifetime.Err() != nil {
					return
				}
				start := time.Now().UTC()
				event.Started, event.Result = &start, "sending"
				d.persist(project, trace, item.index, event)
				// The snapshotted request outlives the inbound request context.
				resp, err := recordingClient.Do(item.request)
				if err != nil {
					event.Result = "delivery failed"
					if item.message != nil {
						event.Messages = &models.WebhookExchange{Request: *item.message}
					}
				} else {
					if item.capture != nil {
						message := captureWebhookMessage(resp.Header, resp.Body, *item.capture)
						event.Messages = &models.WebhookExchange{Request: *item.message, Response: &message}
					} else {
						_, _ = io.CopyN(io.Discard, resp.Body, 4096)
					}
					resp.Body.Close()
					event.Status, event.Result = resp.StatusCode, "response received"
				}
				end := time.Now().UTC()
				event.Finished = &end
				d.persist(project, trace, item.index, event)
				d.event(trace, project, stub, item.index, event.Result, event.Status)
			}(item, event)
		default:
			event.Result = "delivery capacity reached"
			d.persist(project, trace, item.index, event)
			d.event(trace, project, stub, item.index, event.Result, 0)
		}
	}
}

func (d *webhookDispatcher) prepareBatch(batch *webhookBatch, hooks []models.Webhook, r *templateRenderer, project, stub int) {
	for i, hook := range hooks {
		batch.trace = r.request.id
		delivery, err := d.prepare(hook, r)
		if err != nil {
			batch.events = append(batch.events, models.WebhookEvent{Result: err.Error()})
			d.event(r.request.id, project, stub, i, err.Error(), 0)
			continue
		}
		delivery.index = i
		batch.deliveries = append(batch.deliveries, delivery)
		batch.events = append(batch.events, models.WebhookEvent{Result: "scheduled", Method: delivery.request.Method, Origin: recordingOrigin(delivery.request.URL)})
	}
}
