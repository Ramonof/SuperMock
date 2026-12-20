package rest

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/httpdelivery"
	"SuperStub/internal/runnerproxy"
	"golang.org/x/net/http/httpguts"
)

// Only the local playback decoder accepts these fields. Server-side imports
// must still reject proxy rules instead of persisting an empty static response.
type playbackMapping struct {
	wireMapping
	Response *struct {
		wireResponse
		Base   *string           `json:"proxyBaseUrl"`
		Prefix *string           `json:"proxyUrlPrefixToRemove"`
		Add    map[string]string `json:"additionalProxyRequestHeaders"`
		Remove []string          `json:"removeProxyRequestHeaders"`
	} `json:"response"`
}

type playbackProxy struct {
	rewrite      bool
	origins      runnerproxy.Origins
	base, prefix string
	add          map[string]string
	remove       []string
}

func (m *playbackMapping) prepare(origins runnerproxy.Origins) (*playbackProxy, error) {
	res := m.Response
	if res == nil {
		return nil, errors.New("missing response")
	}
	m.wireMapping.Response = &res.wireResponse
	if res.Base == nil {
		if res.Prefix != nil || res.Add != nil || res.Remove != nil {
			return nil, errors.New("proxy options require proxyBaseUrl")
		}
		return nil, nil
	}
	if res.Body != nil || res.JSON != nil || res.Base64 != nil || res.FileName != nil || res.Fault != "" {
		return nil, errors.New("proxyBaseUrl cannot be combined with a body or fault")
	}
	templated := slices.Contains(res.Transformers, "response-template")
	if err := origins.ValidateBase(*res.Base, templated); err != nil {
		return nil, err
	}
	p := &playbackProxy{origins: origins, base: *res.Base, add: res.Add, remove: res.Remove}
	var meta map[string]json.RawMessage
	if json.Unmarshal(m.Metadata, &meta) == nil {
		if raw, ok := meta["supermockRewriteOriginHostname"]; ok && (string(raw) == "null" || json.Unmarshal(raw, &p.rewrite) != nil) {
			return nil, errors.New("expected boolean supermockRewriteOriginHostname")
		}
	}
	if res.Prefix != nil {
		p.prefix = *res.Prefix
		if !strings.HasPrefix(p.prefix, "/") || strings.ContainsAny(p.prefix, "?#\\") {
			return nil, errors.New("expected a path prefix to remove")
		}
	}
	if templated {
		if _, err := compileTemplate(p.base, false, nil); err != nil {
			return nil, errors.New("invalid proxy URL template")
		}
	}
	for _, name := range p.remove {
		if !httpguts.ValidHeaderFieldName(name) {
			return nil, errors.New("invalid proxy header name")
		}
	}
	for name, value := range res.Headers {
		if !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return nil, errors.New("invalid proxy response header")
		}
		switch http.CanonicalHeaderKey(name) {
		case "Content-Length", "Connection", "Transfer-Encoding", "Upgrade", "Trailer", "Keep-Alive", "Proxy-Connection":
			return nil, errors.New("proxy response framing is managed by Runner")
		}
	}
	seen := map[string]bool{}
	for name, value := range p.add {
		key := http.CanonicalHeaderKey(name)
		if seen[key] || !httpguts.ValidHeaderFieldName(name) || !httpguts.ValidHeaderFieldValue(value) {
			return nil, errors.New("invalid or repeated proxy header")
		}
		seen[key] = true
		if templated {
			if _, err := compileTemplate(value, false, nil); err != nil {
				return nil, fmt.Errorf("invalid proxy header template %q", name)
			}
		}
	}
	return p, nil
}

func (p *playbackProxy) serve(w http.ResponseWriter, r *http.Request, stub models.RestStub, path string, target requestTarget, rows models.CSVTable) {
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
	renderer := templateRenderer{request: newRequestMetadata(r, path).withStubPath(stub, target.path), rows: rows, readBody: func() ([]byte, error) {
		if len(body) > 1<<20 {
			return nil, &http.MaxBytesError{Limit: 1 << 20}
		}
		return body, nil
	}}
	templated := stub.Type == "template"
	base := p.base
	if templated {
		stub.ResponseBody = base
		if err := renderTemplateResponse(&stub, &renderer); err != nil {
			writeTemplateError(w, err)
			return
		}
		base = stub.ResponseBody
	}
	if err := p.origins.ValidateBase(base, false); err != nil {
		http.Error(w, "Forbidden", 403)
		return
	}
	headers := r.Header.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	for _, name := range p.remove {
		headers.Del(name)
	}
	remaining := 64 << 10
	for name, value := range p.add {
		if templated {
			value, err = renderer.render(value, remaining)
			if err != nil {
				writeTemplateError(w, err)
				return
			}
		}
		remaining -= len(name) + len(value)
		if remaining < 0 || !httpguts.ValidHeaderFieldValue(value) {
			writeTemplateError(w, errInvalidRenderedHeader)
			return
		}
		headers.Set(name, value)
	}
	suffix := strings.TrimPrefix(target.path, p.prefix)
	if suffix != "" && !strings.HasPrefix(suffix, "/") {
		suffix = "/" + suffix
	}
	dest := base + suffix + strings.TrimPrefix(target.full, target.path)
	reply := p.origins.Forward(runnerproxy.ListenerContext(r), runnerproxy.Request{Rewrite: p.rewrite, URL: dest, Method: r.Method, Headers: headers, Body: body})
	for name, vs := range reply.Headers {
		for _, v := range vs {
			w.Header().Add(name, v)
		}
	}
	var local map[string]string
	if err := json.Unmarshal([]byte(stub.ResponseHeaders), &local); err != nil {
		http.Error(w, "invalid proxy response headers", 500)
		return
	}
	for name, value := range local {
		w.Header().Set(name, value)
	}
	w.WriteHeader(reply.Status)
	if r.Method == http.MethodHead || reply.Status == 204 || reply.Status == 304 {
		return
	}
	if stub.ChunkedDelay != nil {
		httpdelivery.WritePacedBody(r.Context(), w, reply.Body, *stub.ChunkedDelay)
		return
	}
	_, _ = w.Write(reply.Body)
}
