package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordManyDirectoryAndProfile(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".wiremock")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"wiremock.yaml":    "services:\n  billing: {target: 'http://localhost:9010', path: files}\n",
		"wiremock-qa.yaml": "services:\n  billing: {target: 'http://localhost:9011'}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, command := range []string{"many", "record-many"} {
		opts, err := parseServices([]string{command, "--local", "--wiremock-dir", dir, "--profile", "qa"}, io.Discard)
		if err != nil || len(opts) != 1 || opts[0].target.URL != "http://localhost:9011" || opts[0].directory != filepath.Join(dir, "files") || !opts[0].bundle {
			t.Fatal(command, opts, err)
		}
		for _, args := range [][]string{{"--wiremock-dir="}, {"--wiremock-dir", dir, "--config", filepath.Join(dir, "wiremock.yaml")}} {
			if _, err = parseServices(append([]string{command, "--local"}, args...), io.Discard); err == nil {
				t.Fatal("accepted", args)
			}
		}
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Error(err)
		}
	})
	opts, err := parseServices([]string{"record-many", "--local"}, io.Discard)
	if err != nil || len(opts) != 1 || opts[0].directory != filepath.Join(".wiremock", "files") {
		t.Fatal(opts, err)
	}
}
