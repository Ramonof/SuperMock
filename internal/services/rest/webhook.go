package rest

import (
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
	origins map[string]bool
	slots   chan struct{}
	log     *slog.Logger
}

type webhookDelivery struct {
	request *http.Request
	delay   time.Duration
	index   int
}

func newWebhookDispatcher(log *slog.Logger) webhookDispatcher {
	if log == nil {
		log = slog.Default()
	}
	return webhookDispatcher{origins: configuredOrigins(os.Getenv("SUPERMOCK_WEBHOOK_ORIGINS")), slots: make(chan struct{}, 64), log: log}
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
		if !strings.Contains(hook.Method, "{{") && !validWebhookMethod(hook.Method) {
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

func validWebhookMethod(method string) bool {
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
	if err != nil || !ok || !d.origins[recordingOrigin(u)] {
		return delivery, errors.New("invalid or unconfigured webhook origin")
	}
	body, err := r.render(hook.Body, 256<<10)
	if err != nil {
		return delivery, errors.New("could not render webhook body")
	}
	method, err := r.render(hook.Method, 16)
	if err != nil || !validWebhookMethod(method) {
		return delivery, errors.New("invalid rendered webhook method")
	}
	req, err := http.NewRequest(method, u.String(), strings.NewReader(body))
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
	delivery.request = req
	delivery.delay = time.Duration(hook.Delay.SampleMilliseconds()) * time.Millisecond
	return delivery, nil
}

func (d *webhookDispatcher) event(requestID string, project, stub, index int, result string, status int) {
	d.log.Info("webhook", "request_id", requestID, "project", project, "stub", stub, "index", index, "result", result, "status", status)
}

func (d *webhookDispatcher) dispatch(requestID string, project, stub int, deliveries []webhookDelivery) {
	for _, item := range deliveries {
		select {
		case d.slots <- struct{}{}:
			go func(item webhookDelivery) {
				defer func() { <-d.slots }()
				time.Sleep(item.delay)
				// The snapshotted request outlives the inbound request context.
				resp, err := recordingClient.Do(item.request)
				if err != nil {
					d.event(requestID, project, stub, item.index, "delivery failed", 0)
					return
				}
				defer resp.Body.Close()
				_, _ = io.CopyN(io.Discard, resp.Body, 4096)
				d.event(requestID, project, stub, item.index, "response received", resp.StatusCode)
			}(item)
		default:
			d.event(requestID, project, stub, item.index, "delivery capacity reached", 0)
		}
	}
}
