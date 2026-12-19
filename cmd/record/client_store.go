package main

import (
	"crypto/tls"
	"errors"
	"flag"
	"strings"

	"SuperStub/internal/tlsstore"
)

type clientStore struct {
	file, alias string
	password    *string
}

func clientStoreFlags(fs *flag.FlagSet) *clientStore {
	store := new(clientStore)
	fs.Func("client-certificate-store", "PKCS#12 or JKS file for mutual TLS", func(path string) error {
		if strings.TrimSpace(path) == "" || store.file != "" {
			return errors.New("choose one nonempty client certificate store")
		}
		store.file = path
		return nil
	})
	fs.Func("client-certificate-store-password", "password for the client certificate store", func(raw string) error {
		store.password = &raw
		return nil
	})
	fs.Func("client-certificate-store-alias", "private key alias within the client certificate store", func(name string) error {
		if strings.TrimSpace(name) == "" {
			return errors.New("expected a nonempty key alias")
		}
		store.alias = name
		return nil
	})
	return store
}

func (s *clientStore) validate(pem, key string) error {
	if s.file == "" {
		if s.password != nil || s.alias != "" {
			return errors.New("store password and alias require --client-certificate-store")
		}
	} else if pem != "" || key != "" {
		return errors.New("choose a PEM client certificate or --client-certificate-store")
	}
	return nil
}

func (s *clientStore) load() (*tls.Certificate, error) {
	var password string
	if s.password != nil {
		password = *s.password
	}
	cert, err := tlsstore.Load(s.file, password, s.alias)
	if err != nil {
		return nil, err
	}
	return &cert, nil
}
