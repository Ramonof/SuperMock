package rest

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

type recordingPeer struct {
	project int
	origin  string
}

type recordingConfig struct {
	transform    recordingTransform
	transformErr error
	origins      map[string]bool
	clients      map[recordingPeer]*http.Client
	tlsErr       error
}

func loadRecordingConfig(logger *slog.Logger) recordingConfig {
	cfg := recordingConfig{origins: recordingOrigins()}
	cfg.transform, cfg.transformErr = loadRecordingTransformers()
	if cfg.transformErr != nil && logger != nil {
		logger.Error("invalid recording extensions configuration", "error", cfg.transformErr)
	}
	path := os.Getenv("SUPERMOCK_RECORDING_TLS_FILE")
	if path != "" {
		cfg.clients, cfg.tlsErr = loadRecordingClients(path, cfg.origins)
		if cfg.tlsErr != nil {
			if logger == nil {
				logger = slog.Default()
			}
			logger.Error("invalid recording TLS configuration", "error", cfg.tlsErr)
		}
	}
	return cfg
}

type recordingTLSProfile struct {
	ProjectID int    `json:"projectId"`
	Origin    string `json:"origin"`
	CertFile  string `json:"certFile"`
	KeyFile   string `json:"keyFile"`
	CAFile    string `json:"caFile"`
}

func loadRecordingClients(path string, origins map[string]bool) (map[recordingPeer]*http.Client, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	var profiles []recordingTLSProfile
	if err := decoder.Decode(&profiles); err != nil || profiles == nil || decoder.Decode(new(any)) != io.EOF {
		return nil, errors.New("expected one JSON array of recording TLS profiles")
	}
	clients := make(map[recordingPeer]*http.Client, len(profiles))
	for i, p := range profiles {
		u, err := url.Parse(p.Origin)
		if err != nil || !validRecordingURL(u) || u.Scheme != "https" || (u.Path != "" && u.Path != "/") || !origins[recordingOrigin(u)] || p.ProjectID < 1 {
			return nil, fmt.Errorf("profile %d requires a project ID and an allowed HTTPS origin", i+1)
		}
		peer := recordingPeer{p.ProjectID, recordingOrigin(u)}
		if clients[peer] != nil {
			return nil, fmt.Errorf("duplicate project and origin in profile %d", i+1)
		}
		config, err := p.load(filepath.Dir(path))
		if err != nil {
			return nil, fmt.Errorf("profile %d: %w", i+1, err)
		}
		clients[peer] = newRecordingClient(config)
	}
	return clients, nil
}

func (p recordingTLSProfile) load(dir string) (*tls.Config, error) {
	if (p.CertFile == "") != (p.KeyFile == "") || (p.CertFile == "" && p.CAFile == "") {
		return nil, errors.New("provide a certificate and key pair, a CA bundle, or both")
	}
	resolve := func(name string) string {
		if filepath.IsAbs(name) {
			return name
		}
		return filepath.Join(dir, name)
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if p.CertFile != "" {
		cert, err := tls.LoadX509KeyPair(resolve(p.CertFile), resolve(p.KeyFile))
		if err != nil {
			return nil, fmt.Errorf("loading client certificate: %w", err)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	if p.CAFile != "" {
		pemData, err := os.ReadFile(resolve(p.CAFile))
		if err != nil {
			return nil, err
		}
		cfg.RootCAs = x509.NewCertPool()
		if !cfg.RootCAs.AppendCertsFromPEM(pemData) {
			return nil, errors.New("CA file contains no certificates")
		}
	}
	return cfg, nil
}
