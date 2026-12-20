package rest

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"

	"SuperStub/internal/domain/models"
	"SuperStub/internal/runnerproxy"
)

type LocalRecordingTarget struct {
	ClientCertificate              *tls.Certificate `json:"-"`
	Rules                          *RecordingRules
	URL, CertFile, KeyFile, CAFile string
	NoRewriteOriginHostname        bool
}

// TLSConfig loads optional upstream credentials for an HTTP or gRPC recorder.
func (t LocalRecordingTarget) TLSConfig(scheme string) (*tls.Config, error) {
	if t.ClientCertificate == nil && t.CertFile == "" && t.KeyFile == "" && t.CAFile == "" {
		return nil, nil
	}
	if scheme != "https" {
		return nil, errors.New("TLS settings require an HTTPS target")
	}
	p := recordingTLSProfile{CertFile: t.CertFile, KeyFile: t.KeyFile, CAFile: t.CAFile}
	if p.KeyFile == "" {
		p.KeyFile = p.CertFile
	}
	if t.ClientCertificate == nil {
		return p.load(".")
	}
	if p.CertFile != "" || p.KeyFile != "" {
		return nil, errors.New("multiple client certificate sources")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if p.CAFile != "" {
		var err error
		cfg, err = p.load(".")
		if err != nil {
			return nil, err
		}
	}
	cfg.Certificates = []tls.Certificate{*t.ClientCertificate}
	return cfg, nil
}

// Handler forwards origin-form requests to a fixed upstream. Each completed
// exchange is exported as one mapping. A nil sink streams both directions
// without building a mapping.
func (t LocalRecordingTarget) Handler(save func(context.Context, string, []byte) (string, error)) (http.Handler, error) {
	base, err := url.Parse(t.URL)
	if err != nil || !validRecordingURL(base) {
		return nil, errors.New("expected an HTTP(S) target without credentials, fragment or query")
	}
	client := recordingClient
	cfg, err := t.TLSConfig(base.Scheme)
	if err != nil {
		return nil, err
	}
	if cfg != nil {
		client = newRecordingClient(cfg)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.IsAbs() || r.URL.Host != "" || r.URL.Path == "*" {
			http.Error(w, "expected a relative request path", 400)
			return
		}
		target := requestTarget{path: r.URL.EscapedPath(), full: r.URL.RequestURI()}
		var rewrite *runnerproxy.OriginRewrite
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && !t.NoRewriteOriginHostname {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			rewrite = runnerproxy.NewOriginRewrite(base, addr.String(), scheme)
		}
		var saveMapping func(context.Context, models.RestStub, []byte) (string, error)
		if save != nil {
			saveMapping = func(ctx context.Context, stub models.RestStub, body []byte) (string, error) {
				m, err := mappingFromStub(stub)
				if err != nil {
					return "", err
				}
				if t.Rules != nil {
					keep, err := t.Rules.transform(&m, r, target, body)
					if err != nil {
						return "", err
					}
					if !keep {
						return "discarded", nil
					}
				}
				data, err := json.Marshal(m)
				if err != nil {
					return "", err
				}
				return save(ctx, m.Name, data)
			}
		}
		forwardRecording(w, r, 0, target, *base, client, rewrite, saveMapping)
	}), nil
}

// RecordedExchangeMapping applies the same matcher, response header and
// binary body rules as the recording proxy without issuing an HTTP request.
func RecordedExchangeMapping(method, target string, body []byte, status int, headers http.Header, reply []byte) ([]byte, error) {
	switch method {
	case "GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE":
	default:
		return nil, errors.New("unsupported recorded method")
	}
	if status < 200 || status > 599 || len(body) > 1<<20 || len(reply) > 5<<20 {
		return nil, errors.New("invalid recorded status or exchange size")
	}
	stub, err := proxyRecordedStub(0, target, method, body, status, recordingHeaders(headers), reply)
	if err != nil {
		return nil, errors.New("cannot represent this exchange as a stub")
	}
	mapping, err := mappingFromStub(stub)
	if err != nil {
		return nil, err
	}
	return json.Marshal(mapping)
}
