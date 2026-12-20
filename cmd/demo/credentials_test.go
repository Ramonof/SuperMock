package main

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDemoCredentialsUniqueAndPreserved(t *testing.T) {
	template := []byte("AUTH_USER=admin\nAUTH_PASSWORD=example\nAUTH_JWT_SECRET=example\nDB_NAME=demo\n")
	seen := map[string]bool{}
	for i := 0; i < 2; i++ {
		path := filepath.Join(t.TempDir(), ".env")
		var wg sync.WaitGroup
		for j := 0; j < 4; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := createDemoCredentials(path, template); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		first, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(first), "\n") {
			key, v, _ := strings.Cut(line, "=")
			if key == "SUPERMOCK_DB_CONNECTION_KEY" {
				if data, err := base64.StdEncoding.DecodeString(v); err != nil || len(data) != 32 {
					t.Fatal("invalid generated key")
				}
			}
			if key == "AUTH_PASSWORD" || key == "AUTH_JWT_SECRET" || key == "SUPERMOCK_DB_CONNECTION_KEY" {
				if len(v) < 32 || seen[v] {
					t.Fatal("short or reused secret")
				}
				seen[v] = true
			}
		}
		if !bytes.Contains(first, []byte("DB_NAME=demo")) {
			t.Fatal("lost configuration")
		}
		if err := createDemoCredentials(path, template); err != nil {
			t.Fatal(err)
		}
		second, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(first, second) {
			t.Fatal("credentials changed")
		}
	}
	if len(seen) != 6 {
		t.Fatal("missing generated credentials")
	}
}

func TestDemoEnvKeepsExistingAndLegacySettings(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".env")
	legacy := filepath.Join(root, "test.env")
	original := []byte("AUTH_USER=existing\nAUTH_PASSWORD=keep-this-password\nDB_USER='quoted user'\n")
	if err := os.WriteFile(legacy, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ensureEnv(root); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("AUTH_USER=another\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := ensureEnv(root); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("existing settings not preserved: %v", err)
	}
}
func TestDemoEnvFromExample(t *testing.T) {
	root := t.TempDir()
	template, err := os.ReadFile("../../.env.example")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env.example"), template, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ensureEnv(root); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, ".env"))
	if err != nil || !bytes.Contains(got, []byte("LOG_RETENTION_DAYS=0")) || !bytes.Contains(got, []byte("SUPERMOCK_DB_CONNECTION_KEY=")) {
		t.Fatalf("missing demo settings: %v", err)
	}
}
