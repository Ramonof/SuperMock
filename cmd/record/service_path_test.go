package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackfillServicePath(t *testing.T) {
	config := writeManifest(t, "# keep this comment\nservices:\n  orders: {project: 7} # preserve\n  other: {port: 8001, https: {port: 8002, certificate: {pem: demo.pem}}}\n")
	before, _ := os.ReadFile(config)
	o, err := parseOptions([]string{"https://example.org", "--config", config, "--to=local:orders"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(config); !bytes.Equal(data, before) {
		t.Fatal("parsing modified the manifest")
	}
	if _, _, err = o.handler(io.Discard); err != nil {
		t.Fatal(err)
	}
	m, err := loadRecorderManifest(config, "")
	if err != nil {
		t.Fatal(err)
	}
	order := m.Services["orders"]
	if order.Project != 7 || order.Path != "orders" || order.Port < 8003 || m.Services["other"].Path != "" {
		t.Fatal(m)
	}
	expectBundleSize(t, filepath.Join(filepath.Dir(config), "orders"), 0)
	data, _ := os.ReadFile(config)
	if !strings.Contains(string(data), "# keep this comment") || !strings.Contains(string(data), "# preserve") {
		t.Fatal(string(data))
	}
	if _, err = o.sink(); err != nil {
		t.Fatal(err)
	}
	if current, _ := os.ReadFile(config); !bytes.Equal(current, data) {
		t.Fatal("repeat setup rewrote manifest")
	}
}

func TestBackfillOnlySelectedLocalServices(t *testing.T) {
	config := writeManifest(t, "services:\n  orders: {target: 'http://localhost', port: -1}\n  other: {target: 'http://localhost'}\n")
	opts, err := parseServices([]string{"many", "--config", config, "--include-services", "orders", "--local"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range opts {
		if _, _, err := o.handler(io.Discard); err != nil {
			t.Fatal(err)
		}
	}
	m, err := loadRecorderManifest(config, "")
	if err != nil || m.Services["orders"].Port != -1 || m.Services["orders"].Path != "orders" || m.Services["other"].Path != "" {
		t.Fatal(m, err)
	}
}

func TestBackfillRejectsConflictsAndInvalidUpstreams(t *testing.T) {
	for _, tc := range []struct {
		target, other string
		lock          bool
	}{
		{"file:///bad", "{}", false},
		{"http://localhost", "{path: orders}", false},
		{"http://localhost", "{}", true},
	} {
		config := writeManifest(t, "services:\n  orders: {}\n  other: "+tc.other+"\n")
		before, _ := os.ReadFile(config)
		o, err := parseOptions([]string{tc.target, "--config", config, "--to=local:orders"}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if tc.lock {
			if err = os.WriteFile(config+".lock", nil, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err = o.handler(io.Discard); err == nil {
			t.Fatal("accepted", tc)
		}
		if data, _ := os.ReadFile(config); !bytes.Equal(data, before) {
			t.Fatal("modified original", tc)
		}
		if _, err = os.Stat(o.directory); !os.IsNotExist(err) {
			t.Fatal("created directory", tc)
		}
	}
}
