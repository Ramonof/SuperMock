package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	keystore "github.com/pavlo-v-chernykh/keystore-go/v4"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
	pb "google.golang.org/grpc/health/grpc_health_v1"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

const clientStoreSecret = "temporary-password"

func clientStores(t *testing.T, dir string) *tls.Config {
	t.Helper()
	client, key := newTestClientIdentity(t)
	pfx, err := pkcs12.Modern.Encode(key, client, nil, clientStoreSecret)
	if err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "client.p12", string(pfx))
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	store := keystore.New()
	entry := keystore.PrivateKeyEntry{CreationTime: time.Now(), PrivateKey: pkcs8, CertificateChain: []keystore.Certificate{{Type: "X.509", Content: client.Raw}}}
	if err = store.SetPrivateKeyEntry("recorder", entry, []byte(clientStoreSecret)); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err = store.Store(&buf, []byte(clientStoreSecret)); err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "client.jks", buf.String())
	server, err := loopbackCertificate()
	if err != nil {
		t.Fatal(err)
	}
	writePlayback(t, dir, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate[0]})))
	pool := x509.NewCertPool()
	pool.AddCert(client)
	return &tls.Config{Certificates: []tls.Certificate{server}, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: pool, MinVersion: tls.VersionTLS12}
}

func TestClientStoreRecordMutualTLS(t *testing.T) {
	dir := t.TempDir()
	origin := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.VerifiedChains) == 0 || r.TLS.PeerCertificates[0].Subject.CommonName != "unit-test-client" {
			t.Error("unverified client")
		}
		io.WriteString(w, "authenticated")
	}))
	origin.TLS = clientStores(t, dir)
	origin.StartTLS()
	defer origin.Close()
	t.Setenv("WMC_RECORD_CLIENT_CERTIFICATE_STORE_PASSWORD", clientStoreSecret)
	for _, name := range []string{"client.p12", "client.jks"} {
		t.Run(name, func(t *testing.T) {
			args := []string{"record", origin.URL, "-p", "random", "--out", t.TempDir(), "--ca", filepath.Join(dir, "ca.pem"), "--client-certificate-store", filepath.Join(dir, name)}
			if name == "client.jks" {
				t.Setenv("WMC_RECORD_CLIENT_CERTIFICATE_STORE_PASSWORD", "ignored")
				args = append(args, "--client-certificate-store-password", clientStoreSecret, "--client-certificate-store-alias=recorder")
			}
			opts, err := parseServices(args, io.Discard)
			if err != nil {
				t.Fatal(err)
			}
			addr, _ := startLoggedService(t, opts, "Recording")
			if got := playbackRequest(t, "GET", addr+"/", "", 200); got != "authenticated" {
				t.Fatal(got)
			}
		})
	}
}

func TestClientStoreRecordManyGRPC(t *testing.T) {
	dir := t.TempDir()
	healthFixture(t, dir)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	upstream := grpc.NewServer(grpc.Creds(credentials.NewTLS(clientStores(t, dir))))
	pb.RegisterHealthServer(upstream, health.NewServer())
	go upstream.Serve(listener)
	t.Cleanup(upstream.Stop)
	writePlayback(t, dir, "wiremock.yaml", "services:\n  health: {type: gRPC, descriptor: health/grpc.dsc, target: 'https://"+listener.Addr().String()+"', ca: ca.pem, out: calls}\n")
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE", filepath.Join(dir, "client.jks"))
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_PASSWORD", clientStoreSecret)
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_ALIAS", "recorder")
	opts, err := parseServices([]string{"record-many", "--wiremock-dir", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	addr, _ := startLoggedService(t, opts, "Recording health")
	c := checkHealth(t, addr, insecure.NewCredentials())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reply, err := c.Check(ctx, &pb.HealthCheckRequest{})
	if err != nil || reply.Status != pb.HealthCheckResponse_SERVING {
		t.Fatal(reply, err)
	}
}

func TestClientStorePrecedenceAndErrors(t *testing.T) {
	dir := t.TempDir()
	clientStores(t, dir)
	store := filepath.Join(dir, "client.jks")
	writePlayback(t, dir, "wiremock.yaml", `services:
  a: {target: 'https://a.example', out: a}
  b: {target: 'http://b.example', out: b}
  c: {target: 'https://c.example', out: c, cert: own.pem}
  d: {target: 'https://d.example', out: d}
`)
	args := []string{"record-many", "--wiremock-dir", dir}
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE", "old.pem")
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_PASSWORD", clientStoreSecret)
	opts, err := parseServices(append(args, "--client-certificate-store", store), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if opts[0].target.ClientCertificate == nil || opts[3].target.ClientCertificate != opts[0].target.ClientCertificate || opts[1].target.ClientCertificate != nil || opts[2].target.ClientCertificate != nil || opts[2].target.CertFile != filepath.Join(dir, "own.pem") {
		t.Fatal("incorrect credential inheritance")
	}
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE", "missing.jks")
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE_STORE_ALIAS", "missing")
	opts, err = parseServices(append(args, "-c", "local.pem"), io.Discard)
	if err != nil || opts[0].target.CertFile != "local.pem" || opts[0].target.ClientCertificate != nil {
		t.Fatal("PEM override", err)
	}
	for _, bad := range [][]string{
		{"--client-certificate-store-password", clientStoreSecret},
		{"--client-certificate-store-alias=missing"},
		{"--client-certificate-store="},
		{"--client-certificate-store", store, "--cert", "also.pem"},
		{"--client-certificate-store", store, "--key", "also.key"},
		{"--client-certificate-store", store, "--client-certificate-store-password", "wrong-password"},
		{"--client-certificate-store", store, "--client-certificate-store-password", clientStoreSecret, "--client-certificate-store-alias", "missing"},
	} {
		var stderr strings.Builder
		_, err := parseOptions(append([]string{"record", "https://example.org", "--out", dir}, bad...), &stderr)
		if err == nil || strings.Contains(err.Error()+stderr.String(), clientStoreSecret) || strings.Contains(err.Error()+stderr.String(), "wrong-password") {
			t.Fatal("expected sanitized credential error")
		}
	}
	if _, err = parseOptions([]string{"record", "http://example.org", "--out", dir, "--client-certificate-store", store, "--client-certificate-store-password", clientStoreSecret}, io.Discard); err == nil {
		t.Fatal("plaintext accepted")
	}
}
