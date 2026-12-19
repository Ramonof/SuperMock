package tlsstore

import (
	"bytes"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"
	"time"

	keystore "github.com/pavlo-v-chernykh/keystore-go/v4"
)

func TestJKSIdentitiesAndTrustedEntries(t *testing.T) {
	root, issuer := testCertificate(t, "root", nil, nil)
	leaf, key := testCertificate(t, "leaf", root, issuer)
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	store := keystore.New()
	trust := keystore.Certificate{Type: "X.509", Content: root.Raw}
	if err = store.SetTrustedCertificateEntry("a-root", keystore.TrustedCertificateEntry{CreationTime: time.Now(), Certificate: trust}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "java.store")
	const password = "test-secret"
	save := func() {
		t.Helper()
		var data bytes.Buffer
		if err := store.Store(&data, []byte(password)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if _, err = Load(path, password, ""); err != errIdentity {
		t.Fatal("trust-only store accepted", err)
	}
	entry := keystore.PrivateKeyEntry{CreationTime: time.Now(), PrivateKey: der, CertificateChain: []keystore.Certificate{{Type: "X.509", Content: leaf.Raw}, trust}}
	if err = store.SetPrivateKeyEntry("leaf", entry, []byte(password)); err != nil {
		t.Fatal(err)
	}
	if err = store.SetPrivateKeyEntry("separate", entry, []byte("other-password")); err != nil {
		t.Fatal(err)
	}
	save()
	for _, alias := range []string{"", "leaf", "LEAF"} {
		cert, err := Load(path, password, alias)
		if err != nil || len(cert.Certificate) != 2 || !cert.Leaf.Equal(leaf) || !bytes.Equal(cert.Certificate[1], root.Raw) {
			t.Fatal(alias, err)
		}
	}
	for _, alias := range []string{"a-root", "absent", "separate"} {
		if _, err = Load(path, password, alias); err == nil {
			t.Fatal("unexpected key", alias)
		}
	}
	if _, err = Load(path, "wrong", "leaf"); err != errStore {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]byte{data[:10], append(data, 1)} {
		if err = os.WriteFile(path, invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = Load(path, password, "leaf"); err == nil {
			t.Fatal("invalid JKS accepted")
		}
	}
}
