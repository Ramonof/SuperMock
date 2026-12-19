// Package tlsstore loads local TLS identities without exporting private keys
// to files or adding certificates to a system trust store.
package tlsstore

import (
	"bytes"
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"os"
)

const maxStoreBytes = 16 << 20

var (
	errStore    = errors.New("cannot read key store: check its format and password")
	errIdentity = errors.New("key store has no matching private key and certificate for the selected alias")
)

func Load(path, password, alias string) (tls.Certificate, error) {
	f, err := os.Open(path)
	if err != nil {
		return tls.Certificate{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return tls.Certificate{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxStoreBytes {
		return tls.Certificate{}, errors.New("expected a regular key store file of at most 16 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStoreBytes+1))
	if err != nil {
		return tls.Certificate{}, err
	}
	defer clear(data)
	if len(data) == 0 || len(data) > maxStoreBytes {
		return tls.Certificate{}, errStore
	}
	if bytes.HasPrefix(data, []byte{0xfe, 0xed, 0xfe, 0xed}) {
		return loadJKS(data, password, alias)
	}
	return loadPKCS12(data, password, alias)
}

// Verify that the leaf belongs to the selected key. Only send the chain
// leading from that leaf, never unrelated identities from the same store.
func identity(key any, leaf *x509.Certificate, others []*x509.Certificate) (tls.Certificate, error) {
	signer, ok := key.(crypto.Signer)
	if !ok || leaf == nil {
		return tls.Certificate{}, errIdentity
	}
	pub, ok := signer.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(leaf.PublicKey) {
		return tls.Certificate{}, errIdentity
	}
	pair := tls.Certificate{PrivateKey: signer, Leaf: leaf, Certificate: [][]byte{leaf.Raw}}
	used := map[*x509.Certificate]bool{leaf: true}
	for child := leaf; child != nil; {
		var issuer *x509.Certificate
		for _, ca := range others {
			if !used[ca] && bytes.Equal(child.RawIssuer, ca.RawSubject) && child.CheckSignatureFrom(ca) == nil {
				issuer = ca
				used[ca] = true
				pair.Certificate = append(pair.Certificate, ca.Raw)
				break
			}
		}
		child = issuer
	}
	return pair, nil
}
