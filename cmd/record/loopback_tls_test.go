package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/credentials"
	pb "google.golang.org/grpc/health/grpc_health_v1"
)

func TestLoopbackCertificateHTTPAndGRPC(t *testing.T) {
	dir := t.TempDir()
	healthFixture(t, dir)
	writePlayback(t, dir, "shop/stub-mappings.yaml", `mappings:
  - request: {method: GET, urlPath: /}
    response: {body: secured}
`)
	writePlayback(t, dir, "wiremock.yaml", `services:
  health: {type: gRPC, https: {port: -1}}
  shop: {https: {port: -1}}
`)
	path := filepath.Join(dir, "local-public.pem")
	urls := startPlayback(t, 2, "--wiremock-dir", dir, "--tls-cert-out", path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" || len(rest) != 0 || bytes.Contains(data, []byte("PRIVATE KEY")) {
		t.Fatal("expected one public certificate")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || cert.IsCA || cert.VerifyHostname("localhost") != nil || cert.VerifyHostname("external.example") == nil {
		t.Fatal("unexpected certificate identity", err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections()
	resp, err := client.Get(urls["shop (TLS)"])
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.TLS == nil || string(body) != "secured" {
		t.Fatal(string(body), err)
	}
	if !strings.HasPrefix(urls["health"], "grpcs://") {
		t.Fatal(urls)
	}
	health := checkHealth(t, urls["health"], credentials.NewClientTLSFromCert(roots, "localhost"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := health.Check(ctx, &pb.HealthCheckRequest{})
	if err != nil || result.Status != pb.HealthCheckResponse_SERVING {
		t.Fatal(result, err)
	}
	other, err := loopbackCertificate()
	if err != nil || bytes.Equal(other.Certificate[0], cert.Raw) {
		t.Fatal("reused certificate", err)
	}
	if err = saveLoopbackCertificate(path, &other); err == nil {
		t.Fatal("overwrote trust file")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, data) {
		t.Fatal("changed trust file", err)
	}
}

func TestLoopbackTLSRecordingAndExportValidation(t *testing.T) {
	cfg := writeManifest(t, "services: {shop: {target: 'http://127.0.0.1:8002', https: {port: -1}}}")
	services, err := parseServices([]string{"record-many", "--config", cfg, "--local", "--tls-cert-out", "test.pem"}, io.Discard)
	if err != nil || len(services) != 1 || !services[0].autoTLS || services[0].tlsCertOut != "test.pem" || services[0].port != 0 {
		t.Fatal(services, err)
	}
	path := filepath.Join(t.TempDir(), "must-not-exist.pem")
	if err = saveLoopbackCertificate(path, nil); err == nil {
		t.Fatal("exported a missing certificate")
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
