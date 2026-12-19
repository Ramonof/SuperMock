package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"path/filepath"
	"strings"
	"time"
)

// A new, non-CA server certificate is shared only within this invocation.
// The private key is never serialized or added to a machine trust store.
func loopbackCertificate() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	leaf := &x509.Certificate{
		SerialNumber: serial.Add(serial, big.NewInt(1)),
		Subject:      pkix.Name{CommonName: "SuperMock localhost"},
		NotBefore:    now.Add(-5 * time.Minute), NotAfter: now.Add(7 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"localhost"},
		IPAddresses:           []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, leaf, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func inheritListenerCertificate(local, base *listenerCertificate) *listenerCertificate {
	if local == nil {
		return base
	}
	if local.PEM != "" || local.KeyStore != "" || base == nil || base.KeyStore == "" || local.Alias == "" && local.Password == nil {
		return local
	}
	merged := *base
	if local.Alias != "" {
		merged.Alias = local.Alias
	}
	if local.Password != nil {
		merged.Password = local.Password
	}
	return &merged
}

func (o *options) configureHTTPS(manifest string, h *recordingHTTPS) error {
	o.httpsPort = max(0, h.Port)
	if h.Certificate == nil {
		o.autoTLS = true
		return nil
	}
	cert := *h.Certificate
	if cert.KeyStore != "" {
		if strings.TrimSpace(cert.KeyStore) == "" || cert.PEM != "" {
			return errors.New("choose certificate.keystore or certificate.pem")
		}
		if !filepath.IsAbs(cert.KeyStore) {
			cert.KeyStore = filepath.Join(filepath.Dir(manifest), cert.KeyStore)
		}
		o.serverStore = &cert
		return nil
	}
	if cert.Alias != "" || cert.Password != nil {
		return errors.New("certificate.alias and password require a keystore")
	}
	if strings.TrimSpace(h.Certificate.PEM) == "" {
		return errors.New("expected a nonempty certificate.pem")
	}
	o.serverPEM = h.Certificate.PEM
	if !filepath.IsAbs(o.serverPEM) {
		o.serverPEM = filepath.Join(filepath.Dir(manifest), o.serverPEM)
	}
	return nil
}

func saveLoopbackCertificate(path string, cert *tls.Certificate) error {
	if cert == nil {
		return errors.New("--tls-cert-out requires an HTTPS service without a configured certificate")
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]})
	return (pullFile{path, public}).publish(false)
}
