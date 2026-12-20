package main

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Publish a complete credentials file without replacing an existing installation.
func createDemoCredentials(path string, template []byte) error {
	lines := strings.Split(string(template), "\n")
	found := map[string]bool{}
	for i, line := range lines {
		key, _, ok := strings.Cut(line, "=")
		if !ok || (key != "AUTH_PASSWORD" && key != "AUTH_JWT_SECRET" && key != "SUPERMOCK_DB_CONNECTION_KEY") {
			continue
		}
		if found[key] {
			return fmt.Errorf("duplicate %s in demo template", key)
		}
		var secret [32]byte
		if _, err := rand.Read(secret[:]); err != nil {
			return err
		}
		encoding := base64.RawURLEncoding
		if key == "SUPERMOCK_DB_CONNECTION_KEY" {
			encoding = base64.StdEncoding
		}
		lines[i] = key + "=" + encoding.EncodeToString(secret[:])
		found[key] = true
	}
	if !found["SUPERMOCK_DB_CONNECTION_KEY"] {
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return err
		}
		lines = append(lines, "SUPERMOCK_DB_CONNECTION_KEY="+base64.StdEncoding.EncodeToString(key[:]), "")
	}
	if !found["AUTH_PASSWORD"] || !found["AUTH_JWT_SECRET"] {
		return errors.New("demo template requires AUTH_PASSWORD and AUTH_JWT_SECRET")
	}
	return publishDemoEnv(path, []byte(strings.Join(lines, "\n")))
}

func publishDemoEnv(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".supermock-credentials-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return err
	}
	if err = os.Link(file.Name(), path); errors.Is(err, os.ErrExist) {
		return nil
	}
	return err
}
