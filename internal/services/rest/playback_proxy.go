package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
	"golang.org/x/net/http/httpguts"
)

func validateProxyResponse(stub models.RestStub, variables map[string]boundVariable) error {
	p, err := parseProxyResponse(stub.ResponseBody)
	if err != nil {
		return err
	}
	if stub.Fault != "" {
		return errors.New("proxy cannot be combined with a fault")
	}
	if err := runnerproxy.ValidateBaseSyntax(*p.Base, p.Templated); err != nil {
		return err
	}
	var headers map[string]string
	if stub.ResponseHeaders != "" && json.Unmarshal([]byte(stub.ResponseHeaders), &headers) != nil {
		return errors.New("invalid response headers")
	}
	if p.Prefix != nil && (!strings.HasPrefix(*p.Prefix, "/") || strings.ContainsAny(*p.Prefix, "?#\\")) {
		return errors.New("expected a path prefix to remove")
	}
	if p.Templated {
		if _, err := compileTemplate(*p.Base, false, variables); err != nil {
			return errors.New("invalid proxy URL template")
		}
		if err := validateHeaderTemplates(stub.ResponseHeaders, variables); err != nil {
			return err
		}
	}
	for _, name := range p.Remove {
		if !httpguts.ValidHeaderFieldName(name) {
			return errors.New("invalid proxy header name")
		}
	}
	for name, value := range headers {
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return errors.New("invalid proxy response header")
		}
		switch http.CanonicalHeaderKey(name) {
		case "Content-Length", "Connection", "Transfer-Encoding", "Upgrade", "Trailer", "Keep-Alive", "Proxy-Connection":
			return errors.New("proxy response framing is managed by SuperMock")
		}
	}
	seen := map[string]bool{}
	for name, value := range p.Add {
		key := http.CanonicalHeaderKey(name)
		if seen[key] || !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return errors.New("invalid or repeated proxy header")
		}
		seen[key] = true
		if p.Templated {
			if _, err := compileTemplate(value, false, variables); err != nil {
				return fmt.Errorf("invalid proxy header template %q", name)
			}
		}
	}
	return nil
}

// The proxy is request-local. Expand URLs and headers with the same bound
// variables, CSV rows and dynamic state snapshot as the other response types.
// Forwarding itself happens only after the state transaction has finished.
func (p *proxyResponse) render(stub *models.RestStub, renderer *templateRenderer) error {
	stub.ResponseBody = *p.Base
	if err := renderTemplateResponse(stub, renderer); err != nil {
		return err
	}
	*p.Base = stub.ResponseBody
	stub.Type = "proxy"
	remaining := 64 << 10
	for name, value := range p.Add {
		rendered, err := renderer.render(value, remaining)
		if err != nil {
			return err
		}
		remaining -= len(name) + len(rendered)
		if remaining < 0 || !httpguts.ValidHeaderFieldValue(rendered) {
			return errInvalidRenderedHeader
		}
		p.Add[name] = rendered
	}
	return nil
}

func (s *Rest) serveProxy(w http.ResponseWriter, r *http.Request, project int, stub models.RestStub, target requestTarget, p *proxyResponse) {
	if r.Header.Get(runnerproxy.Hop) != "" {
		http.Error(w, "proxy loop", http.StatusLoopDetected)
		return
	}
	origins := s.proxyOrigins[project]
	base := *p.Base
	if origins.ValidateBase(base, false) != nil {
		http.Error(w, "Forbidden", 403)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, runnerproxy.MaxBody))
	if err != nil {
		var limit *http.MaxBytesError
		if errors.As(err, &limit) {
			http.Error(w, "proxy request exceeds 20 MiB", 413)
		} else {
			http.Error(w, "failed to read proxy request", 400)
		}
		return
	}
	headers := r.Header.Clone()
	ctx := runnerproxy.ListenerContext(r)
	if _, local := s.stubProvider.(*playbackStore); !local {
		headers = recordingRequestHeaders(r.Header)
		ctx = runnerproxy.ProjectContext(r, project)
	}
	if headers == nil {
		headers = make(http.Header)
	}
	for _, name := range p.Remove {
		headers.Del(name)
	}
	for name, value := range p.Add {
		headers.Set(name, value)
	}
	suffix := target.path
	if p.Prefix != nil {
		suffix = strings.TrimPrefix(suffix, *p.Prefix)
	}
	if suffix != "" && !strings.HasPrefix(suffix, "/") {
		suffix = "/" + suffix
	}
	dest := base + suffix + strings.TrimPrefix(target.full, target.path)
	reply := origins.Forward(ctx, runnerproxy.Request{Rewrite: p.Rewrite, URL: dest, Method: r.Method, Headers: headers, Body: body})
	stub.ResponseStatus = reply.Status
	s.writeHTTPResponse(w, r, stub, reply.Body, "", reply.Headers)
}
