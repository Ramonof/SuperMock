package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecorderHTTPSListenerAndRedirect(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next := "http://" + r.Host + "/next"
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Location", next)
		fmt.Fprint(w, next)
	}))
	defer upstream.Close()
	manifest := writeManifest(t, "services:\n  billing:\n    target: "+upstream.URL+"\n    https:\n      port: -1\n      certificate: {pem: proxy.pem}\n")
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	defer fixture.Close()
	cert := fixture.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})...)
	if err = os.WriteFile(filepath.Join(filepath.Dir(manifest), "proxy.pem"), pair, 0600); err != nil {
		t.Fatal(err)
	}
	services, err := parseServices([]string{"record-many", "--local", "--config", manifest, "--max-batch-requests=5"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	defer reader.Close()
	done := make(chan error, 1)
	go func() { err := run(ctx, services, writer, io.Discard); writer.CloseWithError(err); done <- err }()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	base := strings.TrimPrefix(strings.TrimSpace(line), "Recording billing at ")
	if !strings.HasPrefix(base, "https://127.0.0.1:") {
		t.Fatal(line)
	}
	roots := x509.NewCertPool()
	roots.AddCert(fixture.Certificate())
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}, Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	res, err := client.Get(base + "/start")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil || res.TLS == nil || res.Header.Get("Location") != base+"/next" || string(body) != base+"/next" {
		t.Fatal(string(body), res.Header, err)
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	expectBundleSize(t, services[0].directory, 1)
}

func TestRecorderRejectsBadHTTPSConfig(t *testing.T) {
	for _, conf := range []string{"{port: 1234, certificate: {}}", "{port: 9000, certificate: {pem: proxy.pem}}", "{port: 65536, certificate: {pem: proxy.pem}}"} {
		config := writeManifest(t, "services:\n  billing:\n    port: 9000\n    target: https://example.org\n    https: "+conf+"\n")
		if _, err := parseServices([]string{"many", "--config", config, "--local"}, io.Discard); err == nil {
			t.Fatal(conf)
		}
	}
	config := writeManifest(t, "services:\n  billing:\n    target: https://example.org\n    https: {port: 0, certificate: {pem: absent.pem}}\n")
	services, err := parseServices([]string{"many", "--config", config, "--local"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = run(ctx, services, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "HTTPS certificate") {
		t.Fatal(err)
	}
	if _, err := os.Stat(services[0].directory); !os.IsNotExist(err) {
		t.Fatal("created recordings with missing certificate", err)
	}
}
