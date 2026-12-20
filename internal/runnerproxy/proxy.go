// Package runnerproxy forwards a selected local stub to an operator-approved
// HTTP origin. Manifests and reloads can supply mappings, never permissions.
package runnerproxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const MaxBody = 20 << 20
const Hop = "X-Supermock-Runner-Hop"

type Origins map[string]bool

func target(raw string) (*url.URL, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "#\\") || strings.ContainsAny(u.Host, "%*") || strings.HasSuffix(u.Host, ":") || strings.ContainsAny(u.Path, "\\\x00\r\n") {
		return nil, "", errors.New("invalid proxy URL")
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return nil, "", errors.New("invalid proxy port")
	}
	return u, u.Scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port), nil
}

func (o *Origins) Add(raw string) error {
	u, key, err := target(raw)
	if err != nil || u.EscapedPath() != "" && u.EscapedPath() != "/" || u.RawQuery != "" || u.ForceQuery {
		return errors.New("expected an HTTP(S) proxy origin with no credentials, path, query or fragment")
	}
	if *o == nil {
		*o = Origins{}
	}
	(*o)[key] = true
	return nil
}

func (o Origins) ValidateBase(base string, templated bool) error {
	if len(o) == 0 {
		return errors.New("proxyBaseUrl requires --allow-proxy-origin")
	}
	if strings.Contains(base, "{{") {
		if !templated {
			return errors.New("proxyBaseUrl template requires response-template")
		}
		// A templated host is known only when processing the matching request.
		return nil
	}
	u, key, err := target(base)
	if err != nil || u.RawQuery != "" || u.ForceQuery || !o[key] {
		return errors.New("invalid or unapproved proxyBaseUrl")
	}
	return nil
}

type Request struct {
	URL     string      `json:"url"`
	Method  string      `json:"method"`
	Headers http.Header `json:"headers"`
	Body    []byte      `json:"body"`
}
type Response struct {
	Status  int         `json:"status"`
	Headers http.Header `json:"headers"`
	Body    []byte      `json:"body"`
}

func Failure(status int) Response {
	return Response{Status: status, Headers: http.Header{"Content-Type": {"text/plain; charset=utf-8"}}, Body: []byte(http.StatusText(status) + "\n")}
}

// Leave redirects for the caller. Do not inherit HTTP_PROXY, a cookie jar,
// CLI authentication or a relaxed TLS configuration from recording.
var client = &http.Client{
	Transport:     &http.Transport{DisableCompression: true, MaxResponseHeaderBytes: 1 << 20, IdleConnTimeout: 30 * time.Second},
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func endToEnd(src http.Header) http.Header {
	h := make(http.Header, len(src))
	for k, vs := range src {
		for _, v := range vs {
			h.Add(k, v)
		}
	}
	for _, value := range h.Values("Connection") {
		for _, key := range strings.Split(value, ",") {
			h.Del(strings.TrimSpace(key))
		}
	}
	for _, key := range []string{"Host", "Content-Length", "Connection", "Proxy-Connection", "Keep-Alive", "Proxy-Authorization", "Proxy-Authenticate", "Upgrade", "Transfer-Encoding", "Te", "Trailer", Hop} {
		h.Del(key)
	}
	return h
}

func (o Origins) Forward(ctx context.Context, q Request) Response {
	_, key, err := target(q.URL)
	if err != nil || !o[key] {
		return Failure(http.StatusForbidden)
	}
	switch q.Method {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE":
	default:
		return Failure(http.StatusMethodNotAllowed)
	}
	if len(q.Body) > MaxBody {
		return Failure(http.StatusRequestEntityTooLarge)
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, q.URL, bytes.NewReader(q.Body))
	if err != nil {
		return Failure(http.StatusBadRequest)
	}
	req.Header = endToEnd(q.Headers)
	req.Header.Set(Hop, "1")
	res, err := client.Do(req)
	if err != nil {
		return Failure(http.StatusBadGateway)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 599 {
		return Failure(http.StatusBadGateway)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, MaxBody+1))
	if err != nil || len(body) > MaxBody {
		return Failure(http.StatusBadGateway)
	}
	return Response{Status: res.StatusCode, Headers: endToEnd(res.Header), Body: body}
}
