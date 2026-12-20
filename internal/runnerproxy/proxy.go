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

// ValidateBaseSyntax is also used for portable mappings, before they have
// been assigned to a project. Only ValidateBase grants permission for I/O.
func ValidateBaseSyntax(base string, templated bool) error {
	if strings.TrimSpace(base) == "" {
		return errors.New("expected proxyBaseUrl")
	}
	if strings.Contains(base, "{{") {
		if !templated {
			return errors.New("proxyBaseUrl template requires response-template")
		}
		// A templated host is known only when processing the matching request.
		return nil
	}
	u, _, err := target(base)
	if err != nil || u.RawQuery != "" || u.ForceQuery {
		return errors.New("invalid proxyBaseUrl")
	}
	return nil
}

func (o Origins) ValidateBase(base string, templated bool) error {
	if len(o) == 0 {
		return errors.New("proxyBaseUrl requires --allow-proxy-origin")
	}
	if err := ValidateBaseSyntax(base, templated); err != nil {
		return err
	}
	if strings.Contains(base, "{{") {
		return nil
	}
	_, key, _ := target(base)
	if !o[key] {
		return errors.New("invalid or unapproved proxyBaseUrl")
	}
	return nil
}

type Request struct {
	Rewrite bool        `json:"rewriteOriginHostname"`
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

// Use the listener address, never the client-supplied Host header, to
// generate links. Store only the scheme and actual bound address.
type listenerKey struct{}
type listener struct{ scheme, addr, prefix string }

func ListenerContext(r *http.Request) context.Context { return ProjectContext(r, 0) }

func ProjectContext(r *http.Request, project int) context.Context {
	ctx := r.Context()
	addr, ok := ctx.Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return ctx
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	local := listener{scheme: scheme, addr: addr.String()}
	if project > 0 {
		local.prefix = "/projects/" + strconv.Itoa(project)
	}
	return context.WithValue(ctx, listenerKey{}, local)
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxBody-b.Len() {
		return 0, errors.New("proxy response exceeds limit")
	}
	return b.Buffer.Write(p)
}

// CanForwardMethod is shared by live recording and proxy stubs. Keep this
// policy separate from inbound matching: TRACE can reflect upstream headers.
func CanForwardMethod(method string) bool {
	switch method {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE", "QUERY":
		return true
	default:
		return false
	}
}

// AllowsURL validates the full destination and compares its normalized origin.
func (o Origins) AllowsURL(raw string) bool {
	_, key, err := target(raw)
	return err == nil && o[key]
}

func (o Origins) Forward(ctx context.Context, q Request) Response {
	if !o.AllowsURL(q.URL) {
		return Failure(http.StatusForbidden)
	}
	if !CanForwardMethod(q.Method) {
		return Failure(http.StatusMethodNotAllowed)
	}
	if len(q.Body) > MaxBody {
		return Failure(http.StatusRequestEntityTooLarge)
	}
	headersOut := endToEnd(q.Headers)
	body, err := outboundBody(ctx, headersOut, q.Body)
	if err != nil {
		return Failure(http.StatusRequestEntityTooLarge)
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, q.URL, bytes.NewReader(body))
	if err != nil {
		return Failure(http.StatusBadRequest)
	}
	req.Header = headersOut
	req.Header.Set(Hop, "1")
	var rewrite *OriginRewrite
	if local, ok := ctx.Value(listenerKey{}).(listener); ok && q.Rewrite {
		// Only change the authority. A path supplied by the upstream is part
		// of the link and must survive, even if it matches the request path.
		rewrite = NewOriginRewrite(&url.URL{Scheme: req.URL.Scheme, Host: req.URL.Host}, local.addr, local.scheme)
		if local.prefix != "" {
			for i, spelling := range rewrite.spellings {
				if strings.Contains(spelling.from, "//") {
					rewrite.spellings[i].to += local.prefix
				}
			}
		}
		if req.Header.Get("Range") == "" {
			req.Header.Set("Accept-Encoding", "identity")
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return Failure(http.StatusBadGateway)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 599 {
		return Failure(http.StatusBadGateway)
	}
	headers := endToEnd(res.Header)
	change := rewrite.prepare(headers, q.Method, res.StatusCode, true)
	var dest limitedBuffer
	src := &io.LimitedReader{R: res.Body, N: MaxBody + 1}
	if change && gzipEncoding(strings.TrimSpace(headers.Get("Content-Encoding"))) {
		err = rewrite.copyRewrittenGzip(&dest, src, MaxBody)
	} else {
		err = rewrite.CopyBody(&dest, src, change)
	}
	if err != nil || src.N == 0 || dest.Len() > MaxBody {
		return Failure(http.StatusBadGateway)
	}
	return Response{Status: res.StatusCode, Headers: headers, Body: dest.Bytes()}
}
