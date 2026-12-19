package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"SuperStub/internal/storage"
)

func TestLocalRecordingImportConfig(t *testing.T) {
	manifest := writeManifest(t, "services:\n  orders: {target: 'https://example.org'}\n")
	rules := writeManifest(t, "import:\n  duplicatePolicy: overwrite\n")
	for _, cmd := range [][]string{
		{"many", "--config", manifest, "--local"},
		{"https://example.org", "--to=local:orders", "--config", manifest},
	} {
		opts, err := parseServices(append(cmd, "--import-config-file", rules), io.Discard)
		if err != nil || len(opts) != 1 || opts[0].policy != overwriteDuplicates {
			t.Fatal(opts, err)
		}
	}
	for _, bad := range []string{"import: {}", "import: {duplicatePolicy: bogus}", "import: {duplicatePolicy: ignore, unknown: 1}", "import: {duplicatePolicy: ignore}\n---\n{}"} {
		file := writeManifest(t, bad)
		if _, err := parseServices([]string{"many", "--config", manifest, "--local", "--import-config-file", file}, io.Discard); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := parseOptions([]string{"https://example.org", "--out=files", "--import-config-file", rules}, io.Discard); err == nil {
		t.Fatal("ignored unsupported standalone file policy")
	}
}

func TestDuplicatePoliciesCompareRecordedRequests(t *testing.T) {
	for _, policy := range []duplicatePolicy{ignoreDuplicates, overwriteDuplicates} {
		dir := t.TempDir()
		path := filepath.Join(dir, "stub-mappings.yaml")
		initial := []byte("# preserved\nmappings:\n  - name: custom\n    id: abc\n    priority: 3\n    request: {method: GET, url: /one}\n    response: {body: first}\n")
		if err := os.WriteFile(path, initial, 0600); err != nil {
			t.Fatal(err)
		}
		save, err := localMappingSinkWithPolicy(dir, policy)
		if err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		update := []byte(`{"name":"generated","request":{"url":"/one","method":"GET"},"response":{"body":"second"}}`)
		err = save(ctx, "generated", update)
		if policy == ignoreDuplicates {
			if !errors.Is(err, storage.ErrConflict) {
				t.Fatal(err)
			}
			if data, _ := os.ReadFile(path); !bytes.Equal(data, initial) {
				t.Fatal("ignore touched file")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = save(ctx, "", []byte(`{"mappings":[{"name":"one","request":{"method":"POST","url":"/one"},"response":{"body":"posted"}},{"name":"two","request":{"method":"GET","url":"/one"},"response":{"body":"latest"}}]}`)); err != nil {
			t.Fatal(err)
		}
		expectBundleSize(t, dir, 2)
		data, err := readMappingBundle(dir, true)
		var bundle struct {
			Mappings []struct {
				Name, ID string
				Priority int
				Response struct{ Body string }
			}
		}
		if err != nil || json.Unmarshal(data, &bundle) != nil {
			t.Fatal(string(data), err)
		}
		first := bundle.Mappings[0]
		if first.Name != "custom" || first.ID != "abc" || first.Priority != 3 || first.Response.Body != "latest" || bundle.Mappings[1].Response.Body != "posted" {
			t.Fatal(string(data))
		}
		before, _ := os.ReadFile(path)
		if err = save(ctx, "custom", []byte(`{"name":"custom","request":{"url":"/other"},"response":{}}`)); err == nil {
			t.Fatal("overwrote unrelated mapping")
		}
		if current, _ := os.ReadFile(path); !bytes.Equal(before, current) {
			t.Fatal("failed update changed file")
		}
	}
}
