package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/tlsstore"
	"google.golang.org/grpc/credentials"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func TestPKCS12PlaybackAndRecording(t *testing.T) {
	dir := t.TempDir()
	cert, err := loopbackCertificate()
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	pfx, err := pkcs12.Modern.Encode(cert.PrivateKey, leaf, nil, "temporary")
	if err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "keys/server.p12", string(pfx))
	healthFixture(t, dir)
	writePlayback(t, dir, "orders/stub-mappings.yaml", playbackBody("secure"))
	writePlayback(t, dir, "wiremock.yaml", `global:
  https:
    certificate: {keystore: keys/server.p12, password: temporary}
services:
  orders: {https: {port: -1}}
  health: {type: gRPC, https: {port: -1}}
`)
	urls := startPlayback(t, 2, "--wiremock-dir", dir)
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}}
	defer client.CloseIdleConnections()
	resp, err := client.Get(urls["orders (TLS)"] + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(body) != "secure" {
		t.Fatal(string(body), err)
	}
	health := checkHealth(t, urls["health"], credentials.NewClientTLSFromCert(roots, ""))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := health.Check(ctx, &pb.HealthCheckRequest{})
	if err != nil || result.Status != pb.HealthCheckResponse_SERVING {
		t.Fatal(result, err)
	}

	writePlayback(t, dir, "record.yaml", "services:\n  test: {target: 'https://example.org', out: mappings, https: {port: -1, certificate: {keystore: keys/server.p12, password: must-not-appear}}}\n")
	opts, err := parseServices([]string{"record-many", "--config", filepath.Join(dir, "record.yaml")}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	err = run(ctx, opts, &log, &log)
	if err == nil || strings.Contains(err.Error()+log.String(), "must-not-appear") || log.Len() != 0 {
		t.Fatal("expected failure before listening, without disclosing the password")
	}
}

func TestKeystoreProfileInheritanceAndValidation(t *testing.T) {
	file := writeManifest(t, `global: {https: {certificate: {keystore: all.p12, password: shared, alias: a}}}
services:
  one: {https: {port: 9010, certificate: {alias: b}}}
  two: {https: {port: 9011, certificate: {keystore: own.p12, password: local}}}
  three: {https: {port: 9012}}
`)
	writeProfile(t, file, `services:
  one: {https: {port: 8010}}
  two: {https: {port: 8011, certificate: {alias: c}}}
  three: {}
`)
	m, err := loadRecorderManifest(file, "staging")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string][3]string{"one": {"all.p12", "shared", "b"}, "two": {"own.p12", "local", "c"}, "three": {"all.p12", "shared", "a"}} {
		o, err := playbackOptions(file, key, m.Services[key])
		store := o.serverStore
		if err != nil || store == nil || store.KeyStore != filepath.Join(filepath.Dir(file), want[0]) || store.Password == nil || *store.Password != want[1] || store.Alias != want[2] {
			t.Fatal(key, err)
		}
	}
	for _, config := range []string{"pem: local.pem, keystore: local.p12", "pem: local.pem, alias: x", "alias: missing", "password: unused", "keystore: ' '"} {
		cfg := writeManifest(t, "services:\n  a: {https: {port: -1, certificate: {"+config+"}}}\n")
		m, err := loadRecorderManifest(cfg, "")
		if err == nil {
			_, err = playbackOptions(cfg, "a", m.Services["a"])
		}
		if err == nil {
			t.Fatal("accepted", config)
		}
	}
}

// Exercise Java's native multi-entry format when a JDK is available.
// The remaining tests do not need an external tool.
func TestKeystoreJavaAliases(t *testing.T) {
	keytool, err := exec.LookPath("keytool")
	if err != nil {
		t.Skip("keytool not on PATH")
	}
	for _, kind := range []string{"PKCS12", "JKS"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "java.store")
			for _, name := range []string{"alpha", "beta"} {
				cmd := exec.Command(keytool, "-genkeypair", "-alias", name, "-keyalg", "EC", "-dname", "CN="+name, "-validity", "2", "-keystore", path, "-storetype", kind, "-storepass:env", "SUPERMOCK_TEST_STORE_PASSWORD", "-keypass:env", "SUPERMOCK_TEST_STORE_PASSWORD", "-noprompt")
				cmd.Env = append(os.Environ(), "SUPERMOCK_TEST_STORE_PASSWORD=test-only")
				if output, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(output))
				}
			}
			for alias, want := range map[string]string{"": "alpha", "alpha": "alpha", "beta": "beta"} {
				cert, err := tlsstore.Load(path, "test-only", alias)
				if err != nil || cert.Leaf.Subject.CommonName != want || len(cert.Certificate) != 1 {
					t.Fatal(alias, err)
				}
			}
		})
	}
}
