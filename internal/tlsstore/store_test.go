package tlsstore

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func testCertificate(t *testing.T, name string, parent *x509.Certificate, issuer *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{Subject: pkix.Name{CommonName: name}, SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	if parent == nil {
		tmpl.IsCA = true
		tmpl.BasicConstraintsValid = true
		tmpl.KeyUsage |= x509.KeyUsageCertSign
		parent, issuer = tmpl, key
	}
	data, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, issuer)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(data)
	if err != nil {
		t.Fatal(err)
	}
	return cert, key
}

func TestPKCS12IdentityAndChain(t *testing.T) {
	ca, issuer := testCertificate(t, "issuer", nil, nil)
	leaf, key := testCertificate(t, "test", ca, issuer)
	other, wrong := testCertificate(t, "other", nil, nil)
	const secret = "test-password-12"
	data, err := pkcs12.Modern.Encode(key, leaf, []*x509.Certificate{other, ca}, secret)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "identity.pfx")
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	pair, err := Load(path, secret, "")
	if err != nil || len(pair.Certificate) != 2 || !pair.Leaf.Equal(leaf) || !bytes.Equal(pair.Certificate[1], ca.Raw) {
		t.Fatal("wrong TLS chain", err)
	}
	if _, err = identity(wrong, leaf, nil); err == nil {
		t.Fatal("mismatched private key accepted")
	}
	for _, tc := range []struct{ pass, alias string }{{"incorrect", ""}, {secret, "absent"}} {
		if _, err = Load(path, tc.pass, tc.alias); err == nil || strings.Contains(err.Error(), tc.pass) {
			t.Fatal("expected sanitized store error", err)
		}
	}
	if err = os.WriteFile(path, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(path, secret, ""); err == nil {
		t.Fatal("invalid data accepted")
	}
}

func TestPKCS12MultiIdentitySelection(t *testing.T) {
	first, one := testCertificate(t, "first", nil, nil)
	second, two := testCertificate(t, "second", nil, nil)
	keyBlock := func(key *ecdsa.PrivateKey, name string) *pem.Block {
		data, err := x509.MarshalECPrivateKey(key)
		if err != nil {
			t.Fatal(err)
		}
		return &pem.Block{Type: "PRIVATE KEY", Bytes: data, Headers: map[string]string{"friendlyName": name}}
	}
	blocks := []*pem.Block{keyBlock(one, "alpha"), keyBlock(two, "beta"), {Type: "CERTIFICATE", Bytes: second.Raw}, {Type: "CERTIFICATE", Bytes: first.Raw}}
	for alias, want := range map[string]*x509.Certificate{"": first, "alpha": first, "BETA": second} {
		got, err := selectPKCS12(blocks, alias)
		if err != nil || !got.Leaf.Equal(want) || len(got.Certificate) != 1 {
			t.Fatal(alias, err)
		}
	}
	if _, err := selectPKCS12(blocks[:3], "alpha"); err == nil {
		t.Fatal("substituted another identity")
	}
}
