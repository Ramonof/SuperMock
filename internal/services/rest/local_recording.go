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
)

type LocalRecordingTarget struct {
	URL, CertFile, KeyFile, CAFile string
	NoRewriteOriginHostname        bool
}

// TLSConfig loads optional upstream credentials for an HTTP or gRPC recorder.
func (t LocalRecordingTarget) TLSConfig(scheme string) (*tls.Config, error) {
	if t.CertFile == "" && t.KeyFile == "" && t.CAFile == "" {
		return nil, nil
	}
	if scheme != "https" {
		return nil, errors.New("TLS settings require an HTTPS target")
	}
	p := recordingTLSProfile{CertFile: t.CertFile, KeyFile: t.KeyFile, CAFile: t.CAFile}
	if p.KeyFile == "" {
		p.KeyFile = p.CertFile
	}
	return p.load(".")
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
	var saveMapping func(context.Context, models.RestStub) (string, error)
	if save != nil {
		saveMapping = func(ctx context.Context, stub models.RestStub) (string, error) {
			m, err := mappingFromStub(stub)
			if err != nil {
				return "", err
			}
			data, err := json.Marshal(m)
			if err != nil {
				return "", err
			}
			return save(ctx, stub.Name, data)
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.IsAbs() || r.URL.Host != "" || r.URL.Path == "*" {
			http.Error(w, "expected a relative request path", 400)
			return
		}
		target := requestTarget{path: r.URL.EscapedPath(), full: r.URL.RequestURI()}
		var rewrite *originRewrite
		if addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok && !t.NoRewriteOriginHostname {
			rewrite = newOriginRewrite(base, addr.String())
		}
		forwardRecording(w, r, 0, target, *base, client, rewrite, saveMapping)
	}), nil
}
