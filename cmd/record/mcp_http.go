package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"
)

const mcpBodyLimit = 2 << 20

type httpOrigins map[string]bool

func (o httpOrigins) add(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || !validHTTPURL(u) || u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery {
		return errors.New("expected an HTTP(S) origin without credentials, path, query or fragment")
	}
	o[originKey(u)] = true
	return nil
}

func validHTTPURL(u *url.URL) bool {
	return (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && u.Fragment == "" && u.Opaque == ""
}
func originKey(u *url.URL) string { return u.Scheme + "://" + strings.ToLower(u.Host) }

func (o httpOrigins) permits(api, target *url.URL) bool {
	if !validHTTPURL(target) {
		return false
	}
	if o[originKey(target)] {
		return true
	}
	if originKey(api) != originKey(target) {
		return false
	}
	// Restrict implicit access to the public mock routes. Reject ambiguous
	// paths which a reverse proxy might normalize into a management request.
	prefix := strings.TrimSuffix(api.Path, "/api/v1") + "/projects/"
	if !strings.HasPrefix(target.Path, prefix) || strings.ContainsAny(target.Path, "\\%\x00") || path.Clean(target.Path) != strings.TrimSuffix(target.Path, "/") {
		return false
	}
	project, _, ok := strings.Cut(strings.TrimPrefix(target.Path, prefix), "/")
	id, err := strconv.ParseInt(project, 10, 32)
	return ok && err == nil && id > 0 && strconv.FormatInt(id, 10) == project
}

type httpToolInput struct {
	Method  string            `json:"method"`
	URL     string            `json:"absoluteUrl"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    *string           `json:"body,omitempty"`
	Base64  *string           `json:"bodyAsBase64,omitempty"`
}

func (t *mcpTools) httpRequests(origins httpOrigins, auth httpAuthMap) {
	api, _ := url.Parse(t.admin.base)
	// This client has no admin authentication, cookie jar or redirect handling.
	client := &http.Client{Timeout: t.admin.client.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	registerTool(t, "make_http_request", "Call a mock route or an explicitly allowed HTTP origin. Only configured test credentials are injected. Redirects are not followed. Responses include status, headers and body or bodyAsBase64.", changeTool, func(ctx context.Context, in httpToolInput) (any, error) {
		u, err := url.Parse(in.URL)
		if err != nil || !origins.permits(api, u) && !t.recording.permits(u) {
			return nil, errors.New("expected a configured mock URL or an explicitly allowed HTTP origin")
		}
		if in.Method == "" || strings.EqualFold(in.Method, "CONNECT") {
			return nil, errors.New("expected an HTTP method other than CONNECT")
		}
		data, err := toolBody(in.Body, in.Base64, mcpBodyLimit)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, in.Method, in.URL, bytes.NewReader(data))
		if err != nil {
			return nil, errors.New("invalid HTTP request")
		}
		for name, value := range in.Headers {
			key := http.CanonicalHeaderKey(name)
			if transportHeader(key) {
				return nil, errors.New("routing or transport header not allowed")
			}
			if _, ok := req.Header[key]; ok {
				return nil, errors.New("duplicate HTTP header")
			}
			req.Header.Set(key, value)
		}
		injected := auth.apply(req, origins)
		resp, err := client.Do(req)
		if err != nil {
			return nil, errors.New("HTTP request failed")
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, mcpBodyLimit+1))
		if err != nil || len(body) > mcpBodyLimit {
			return nil, errors.New("unreadable response or body exceeds 2 MiB")
		}
		if echoesCredential(resp.Header, body, injected) {
			return nil, errors.New("response withheld because it contains the configured HTTP credential")
		}
		out := map[string]any{"status": resp.StatusCode, "headers": resp.Header}
		if utf8.Valid(body) && !bytes.ContainsRune(body, 0) {
			out["body"] = string(body)
		} else {
			out["bodyAsBase64"] = base64.StdEncoding.EncodeToString(body)
		}
		return out, nil
	})
}

func toolBody(body, encoded *string, limit int) ([]byte, error) {
	var err error
	if body != nil && encoded != nil {
		return nil, errors.New("choose body or bodyAsBase64")
	}
	var data []byte
	if body != nil {
		data = []byte(*body)
	}
	if encoded != nil {
		if len(*encoded) > base64.StdEncoding.EncodedLen(limit) {
			return nil, errors.New("encoded body exceeds limit")
		}
		data, err = base64.StdEncoding.Strict().DecodeString(*encoded)
		if err != nil {
			return nil, errors.New("invalid bodyAsBase64")
		}
	}
	if len(data) > limit {
		return nil, errors.New("request body exceeds size limit")
	}
	return data, nil
}
