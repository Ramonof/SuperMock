package tlsstore

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"strings"

	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func loadPKCS12(data []byte, password, alias string) (tls.Certificate, error) {
	if alias == "" {
		key, leaf, chain, err := pkcs12.DecodeChain(data, password)
		if err == nil {
			return identity(key, leaf, chain)
		}
	}
	// DecodeChain supports a single identity and does not expose friendlyName.
	// ToPEM exposes those attributes. Its key blocks contain raw PKCS#1 or
	// SEC1 bytes despite the generic label, so parse DER directly in memory.
	blocks, err := pkcs12.ToPEM(data, password)
	if err != nil {
		return tls.Certificate{}, errStore
	}
	defer func() {
		for _, block := range blocks {
			if block.Type == "PRIVATE KEY" {
				clear(block.Bytes)
			}
		}
	}()
	return selectPKCS12(blocks, alias)
}

func selectPKCS12(blocks []*pem.Block, alias string) (tls.Certificate, error) {
	var certs []*x509.Certificate
	var labels []map[string]string
	for _, b := range blocks {
		if b.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return tls.Certificate{}, errStore
		}
		certs = append(certs, cert)
		labels = append(labels, b.Headers)
	}
	for _, b := range blocks {
		if b.Type != "PRIVATE KEY" {
			continue
		}
		name := b.Headers["friendlyName"]
		if alias != "" && name != "" && !strings.EqualFold(name, alias) {
			continue
		}
		var key any
		if rsa, err := x509.ParsePKCS1PrivateKey(b.Bytes); err == nil {
			key = rsa
		} else if ec, err := x509.ParseECPrivateKey(b.Bytes); err == nil {
			key = ec
		} else {
			return tls.Certificate{}, errStore
		}
		for i, cert := range certs {
			if alias != "" && name == "" && !strings.EqualFold(labels[i]["friendlyName"], alias) {
				continue
			}
			if id := b.Headers["localKeyId"]; id != "" && labels[i]["localKeyId"] != "" && id != labels[i]["localKeyId"] {
				continue
			}
			if pair, err := identity(key, cert, certs); err == nil {
				return pair, nil
			}
		}
	}
	return tls.Certificate{}, errIdentity
}
