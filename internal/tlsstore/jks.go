package tlsstore

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"

	keystore "github.com/pavlo-v-chernykh/keystore-go/v4"
)

func loadJKS(data []byte, password, alias string) (tls.Certificate, error) {
	secret := []byte(password)
	defer clear(secret)
	// The library exposes aliases as a map. Sort for deterministic selection
	// when the caller does not name an entry, skipping trust-only certificates.
	store := keystore.New(keystore.WithOrderedAliases())
	reader := bytes.NewReader(data)
	if err := store.Load(reader, secret); err != nil || reader.Len() != 0 {
		return tls.Certificate{}, errStore
	}
	if alias == "" {
		for _, name := range store.Aliases() {
			if store.IsPrivateKeyEntry(name) {
				alias = name
				break
			}
		}
	}
	if !store.IsPrivateKeyEntry(alias) {
		return tls.Certificate{}, errIdentity
	}
	entry, err := store.GetPrivateKeyEntry(alias, secret)
	if err != nil {
		return tls.Certificate{}, errStore
	}
	defer clear(entry.PrivateKey)
	key, err := x509.ParsePKCS8PrivateKey(entry.PrivateKey)
	if err != nil || len(entry.CertificateChain) == 0 {
		return tls.Certificate{}, errIdentity
	}
	chain := make([]*x509.Certificate, len(entry.CertificateChain))
	for i, raw := range entry.CertificateChain {
		cert, err := x509.ParseCertificate(raw.Content)
		if err != nil {
			return tls.Certificate{}, errStore
		}
		chain[i] = cert
	}
	return identity(key, chain[0], chain[1:])
}
