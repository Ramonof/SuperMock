package main

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"SuperStub/internal/services/rest"
)

type eventMessage struct {
	Headers map[string]string `json:"headers,omitempty"`
	Body    *string           `json:"body,omitempty"`
	Base64  *string           `json:"bodyAsBase64,omitempty"`
}
type captureInput struct {
	Request struct {
		eventMessage
		Method string `json:"method"`
		URL    string `json:"url" jsonschema:"Project-relative path with optional query, e.g. /orders?id=4"`
	} `json:"request"`
	Response struct {
		eventMessage
		Status int `json:"status"`
	} `json:"response"`
}

func (r *mcpRecorder) capture(ctx context.Context, in captureInput) (any, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.active == nil {
		return nil, errors.New("no active recording")
	}
	req, res := in.Request, in.Response
	u, err := url.ParseRequestURI(req.URL)
	if err != nil || u.IsAbs() || !strings.HasPrefix(req.URL, "/") || strings.HasPrefix(req.URL, "//") || strings.Contains(u.Path, "\\") {
		return nil, errors.New("expected a relative request path")
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			return nil, errors.New("unexpected relative path segment")
		}
	}
	data, err := toolBody(req.Body, req.Base64, 1<<20)
	if err != nil {
		return nil, err
	}
	reply, err := toolBody(res.Body, res.Base64, 5<<20)
	if err != nil {
		return nil, err
	}
	headers := http.Header{}
	for k, v := range res.Headers {
		key := http.CanonicalHeaderKey(k)
		if key == "" || strings.ContainsAny(key+v, "\r\n\x00") || headers[key] != nil {
			return nil, errors.New("invalid or duplicate response header")
		}
		headers.Set(key, v)
	}
	mapping, err := rest.RecordedExchangeMapping(req.Method, req.URL, data, res.Status, headers, reply)
	if err != nil {
		return nil, err
	}
	outcome, err := r.active.save(ctx, "", mapping)
	if err != nil {
		return nil, err
	}
	return map[string]string{"result": outcome}, nil
}
