package runnerext

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRunnerExtensionsLocalAdminOnly(t *testing.T) {
	for _, tc := range []struct {
		addr, origin, site string
		want               bool
	}{
		{"http://127.0.0.1:1234", "", "", true},
		{"http://localhost:8080", "http://localhost:8080", "same-origin", true},
		{"https://localhost:8443", "https://localhost:8443", "same-origin", true},
		{"http://outside.test", "", "", false},
		{"http://localhost:8080", "http://localhost:8081", "", false},
		{"http://127.0.0.1:8080", "", "cross-site", false},
		{"http://127.0.0.1:8080", "null", "", false},
	} {
		r := httptest.NewRequest("GET", tc.addr+"/__admin/stats", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("Sec-Fetch-Site", tc.site)
		if localAdmin(r) != tc.want {
			t.Fatal(tc)
		}
		if !tc.want {
			w := httptest.NewRecorder()
			new(Engine).ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
		}
	}
}

func TestRunnerExtensionsRejectInvalidBundleBeforeSending(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, s := range []string{`{}`, `{"mappings":null}`, `{"mappings":[{}]}`, `{"mappings":[{"request":{},"response":null}]}`, `{"mappings":[{"request":{},"response":"invalid"}]}`} {
		if err := new(Engine).Load(ctx, []byte(s)); err == nil || err == context.Canceled {
			t.Fatal(s)
		}
	}
}

func TestRunnerExtensionsRejectLinkedJars(t *testing.T) {
	dir := t.TempDir()
	core := filepath.Join(dir, "standalone.jar")
	if err := os.WriteFile(core, nil, 0600); err != nil {
		t.Fatal(err)
	}
	plugins := filepath.Join(dir, "extensions")
	if err := os.Mkdir(plugins, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Discover(core, plugins); err == nil {
		t.Fatal("accepted empty directory")
	}
	if err := os.Symlink(core, filepath.Join(plugins, "reference.jar")); err != nil {
		t.Skip(err)
	}
	if _, err := Discover(core, plugins); err == nil {
		t.Fatal("accepted linked jar")
	}
}
