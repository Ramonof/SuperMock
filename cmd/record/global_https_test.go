package main

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestGlobalPEMForPlaybackAndRecording(t *testing.T) {
	dir := t.TempDir()
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	cert := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})...)
	writePlayback(t, dir, "shared.pem", string(pair))
	writePlayback(t, dir, "wiremock.yaml", `global:
  https:
    certificate: {pem: shared.pem}
services:
  orders:
    target: https://example.org
    https: {port: -1}
  billing:
    target: https://example.org
    https: {port: -1}
  status:
    target: https://example.org
    port: -1
`)
	for _, name := range []string{"orders", "billing", "status"} {
		writePlayback(t, dir, name+"/stub-mappings.yaml", `mappings:
  - request: {method: GET, urlPath: /}
    response: {body: ok}
`)
	}
	urls := startPlayback(t, 3, "--wiremock-dir", dir)
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}}}
	defer client.CloseIdleConnections()
	for _, name := range []string{"orders", "billing"} {
		response, err := client.Get(urls[name+" (TLS)"])
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || string(data) != "ok" || response.TLS == nil {
			t.Fatal(response.Status, err)
		}
	}
	if got := playbackRequest(t, "GET", urls["status"], "", 200); got != "ok" {
		t.Fatal(got)
	}
	services, err := parseServices([]string{"record-many", "--wiremock-dir", dir, "--local"}, io.Discard)
	if err != nil || len(services) != 3 {
		t.Fatal(services, err)
	}
	for _, opt := range services {
		want := filepath.Join(dir, "shared.pem")
		if opt.name == "status" {
			want = ""
		}
		if opt.serverPEM != want {
			t.Fatal(opt.name, opt.serverPEM)
		}
	}
}

func TestServiceCertificateOverridesGlobalAndProfilePortKeepsIt(t *testing.T) {
	cfg := writeManifest(t, `global: {https: {certificate: {pem: global.pem}}}
services:
  shop: {https: {port: 9000, certificate: {pem: shop.pem}}}
  other: {https: {port: 9001}}
`)
	writeProfile(t, cfg, "services: {shop: {https: {port: 9010}}, other: {https: {port: 9011, certificate: {pem: other.pem}}}}")
	m, err := loadRecorderManifest(cfg, "staging")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"shop": "shop.pem", "other": "other.pem"} {
		opt, err := playbackOptions(cfg, key, m.Services[key])
		if err != nil || opt.serverPEM != filepath.Join(filepath.Dir(cfg), want) || opt.httpsPort < 9010 {
			t.Fatal(key, opt, err)
		}
	}
}

func TestProfileCertificateInheritsHTTPSPort(t *testing.T) {
	cfg := writeManifest(t, `services:
  shop: {port: 8080, target: 'https://example.org', out: shop, https: {port: 9443, certificate: {pem: original.pem}}}
`)
	for _, tc := range []struct {
		https string
		port  int
		pem   string
	}{
		{"certificate: {pem: staging.pem}", 9443, "staging.pem"},
		{"", 9443, "original.pem"},
		{"port: 9555", 9555, "original.pem"},
	} {
		writeProfile(t, cfg, "services: {shop: {https: {"+tc.https+"}}}")
		m, err := loadRecorderManifest(cfg, "staging")
		if err != nil {
			t.Fatal(err)
		}
		opt, err := playbackOptions(cfg, "shop", m.Services["shop"])
		if err != nil {
			t.Fatalf("playback %q: %v", tc.https, err)
		}
		recording, err := parseServices([]string{"record-many", "--config", cfg, "--profile", "staging"}, io.Discard)
		if err != nil || len(recording) != 1 {
			t.Fatal(err)
		}
		for _, o := range []options{opt, recording[0]} {
			if o.httpsPort != tc.port || o.port != 8080 || o.serverPEM != filepath.Join(filepath.Dir(cfg), tc.pem) {
				t.Fatalf("%q: port %d, HTTPS %d, PEM %q", tc.https, o.port, o.httpsPort, o.serverPEM)
			}
		}
	}
	writeProfile(t, cfg, "services: {shop: {https: {port: 0}}}")
	m, err := loadRecorderManifest(cfg, "staging")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = playbackOptions(cfg, "shop", m.Services["shop"]); err == nil {
		t.Fatal("explicit zero inherited the base HTTPS port")
	}
}
