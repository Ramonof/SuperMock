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
