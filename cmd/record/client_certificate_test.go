package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestClientCertificateFlags(t *testing.T) {
	args := []string{"record", "https://example.org", "--out", "orders"}
	for _, key := range []string{"-c", "--cert", "--client-certificate"} {
		o, err := parseOptions(append(args, key, "pair.pem"), io.Discard)
		if err != nil || o.target.CertFile != "pair.pem" {
			t.Fatal(key, err)
		}
		for _, bad := range [][]string{{key, ""}, {key, "pair.pem", "-c", "other.pem"}} {
			if _, err := parseOptions(append(args, bad...), io.Discard); err == nil {
				t.Fatal(bad)
			}
		}
	}
	cfg := writeManifest(t, `services:
  a: {target: 'https://example.org', out: a}
  b: {target: 'http://example.org', out: b}
  c: {target: 'https://example.org', cert: local.pem, key: separate.key, out: c}
  d: {target: 'https://example.org', type: gRPC, descriptor: grpc.dsc, out: d}
`)
	t.Setenv("WMC_RECORD_MANY_CLIENT_CERTIFICATE", "default.pem")
	args = []string{"record-many", "--config", cfg}
	for _, key := range []string{"", "-c", "--client-certificate"} {
		want := "default.pem"
		flags := args
		if key != "" {
			want = "cli.pem"
			flags = append(args, key, want)
		}
		opts, err := parseServices(flags, io.Discard)
		if err != nil || len(opts) != 4 {
			t.Fatal(opts, err)
		}
		if opts[0].target.CertFile != want || opts[1].target.CertFile != "" || opts[2].target.CertFile != filepath.Join(filepath.Dir(cfg), "local.pem") || opts[2].target.KeyFile != filepath.Join(filepath.Dir(cfg), "separate.key") || opts[3].target.CertFile != want {
			t.Fatal(opts)
		}
	}
}

func newTestClientIdentity(t *testing.T) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "unit-test-client"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	client, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return client, key
}

func TestClientCertificateRecordManyMutualTLS(t *testing.T) {
	client, key := newTestClientIdentity(t)
	roots := x509.NewCertPool()
	roots.AddCert(client)
	up := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.VerifiedChains) == 0 || !r.TLS.PeerCertificates[0].Equal(client) {
			t.Error("unexpected client identity")
		}
		io.WriteString(w, "authenticated")
	}))
	up.TLS = &tls.Config{ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: roots}
	up.StartTLS()
	defer up.Close()
	cfg := writeManifest(t, "services:\n  orders: {target: '"+up.URL+"', ca: ca.pem, out: orders}\n")
	dir := filepath.Dir(cfg)
	secret, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pair := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: client.Raw}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: secret})...)
	writePlayback(t, dir, "client.pem", string(pair))
	writePlayback(t, dir, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: up.Certificate().Raw})))
	services, err := parseServices([]string{"record-many", "--config", cfg, "-c", filepath.Join(dir, "client.pem")}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	addr, _ := startLoggedService(t, services, "Recording orders")
	if got := playbackRequest(t, "GET", addr+"/", "", 200); got != "authenticated" {
		t.Fatal(got)
	}
}
