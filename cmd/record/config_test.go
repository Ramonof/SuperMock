package main

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Tests of commands that have no credentials must never read the user's login.
func TestMain(m *testing.M) {
	os.Setenv("WMC_CONFIG_DIR", filepath.Join(os.TempDir(), "supermock-tests-"+uuid.NewString()))
	if os.Getenv("SUPERMOCK_MCP_TEST_CHILD") == "" {
		os.Unsetenv("SUPERMOCK_TOKEN")
	}
	for _, name := range []string{"WMC_API_TOKEN", "WMC_API_ENDPOINT", "WMC_CLIENT"} {
		os.Unsetenv(name)
	}
	os.Exit(m.Run())
}

func testConfig(t *testing.T) string {
	t.Helper()
	t.Setenv("WMC_CONFIG_DIR", filepath.Join(t.TempDir(), "private"))
	path, err := cliConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCLIConfigCommands(t *testing.T) {
	path := testConfig(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-secret" || r.URL.Path != "/root/api/v1/projects" {
			t.Error("wrong endpoint or token")
		}
		io.WriteString(w, `[{"id":7,"name":"Inventory"}]`)
	}))
	defer server.Close()
	var out, diag bytes.Buffer
	run := func(want string, args ...string) {
		t.Helper()
		out.Reset()
		if err := runCommand(args, &out, &diag); err != nil || out.String() != want {
			t.Fatalf("%q: %q %v", args, out.String(), err)
		}
	}
	run("", "config", "get", "api_endpoint")
	run("", "config", "set", "api_endpoint", server.URL+"/root/")
	run(server.URL+"/root\n", "config", "get", "api_endpoint")
	out.Reset()
	if err := configCommand([]string{"set", "api_token"}, strings.NewReader("test-secret\r\n"), &out, &diag); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || strings.Contains(diag.String(), "test-secret") {
		t.Fatal("disclosed entered token")
	}
	run("test-secret\n", "config", "get", "api_token")
	if st, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
	out.Reset()
	if err := runCommand([]string{"mock-apis", "list"}, &out, &diag); err != nil || !strings.Contains(out.String(), "Inventory") {
		t.Fatal(err, out.String())
	}
	run("", "config", "unset", "api_token")
	run("", "config", "get", "api_token")
	run(server.URL+"/root\n", "config", "get", "api_endpoint")
	run("", "config", "clear")
	run("", "config", "clear")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}

func TestCLIConfigPrecedenceAndTokenScope(t *testing.T) {
	path := testConfig(t)
	var diag bytes.Buffer
	for _, args := range [][]string{{"set", "api_endpoint", "https://example.org/team"}, {"set", "api_token", "stored"}} {
		if err := configCommand(args, nil, io.Discard, &diag); err != nil {
			t.Fatal(err)
		}
	}
	check := func(api, want, token string) {
		t.Helper()
		c, err := newAdminClient(api)
		if err != nil || c.base != want+"/api/v1" || c.token != token {
			t.Fatalf("unexpected management settings for %q: %v", api, err)
		}
	}
	t.Setenv("WMC_API_TOKEN", "   ")
	check("", "https://example.org/team", "stored")
	for _, other := range []string{"https://example.org/other", "http://example.org/team", "https://other.test", "https://example.org:9443/team"} {
		if _, err := newAdminClient(other); err == nil {
			t.Error("sent stored token to", other)
		}
	}
	t.Setenv("WMC_API_ENDPOINT", "https://ci.test")
	if _, err := newAdminClient(""); err == nil {
		t.Fatal("sent stored token to environment endpoint")
	}
	t.Setenv("WMC_API_TOKEN", "env-secret")
	check("", "https://ci.test", "env-secret")
	check("https://explicit.test", "https://explicit.test", "env-secret")
	if err := configCommand([]string{"set", "api_token", "saved-next"}, nil, io.Discard, &diag); err != nil || !strings.Contains(diag.String(), "WMC_API_TOKEN") {
		t.Fatal(err, diag.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("env-secret")) || strings.Contains(diag.String(), "saved-next") {
		t.Fatal("unexpected secret persistence")
	}
	t.Setenv("SUPERMOCK_TOKEN", "legacy")
	check("", "https://ci.test", "legacy")
	t.Setenv("SUPERMOCK_TOKEN", "")
	t.Setenv("WMC_API_TOKEN", "")
	check("", "https://ci.test", "saved-next")
	t.Setenv("WMC_API_ENDPOINT", "")
	if _, err := newAdminClient(""); err == nil {
		t.Fatal("ignored saved token binding")
	}
}

func TestCLIConfigMalformedAndUnknownValues(t *testing.T) {
	path := testConfig(t)
	var out bytes.Buffer
	for _, args := range [][]string{nil, {"get"}, {"set", "api_token", ""}, {"set", "api_token", "multi\nline"}, {"get", "secret"}, {"unset", "api_token", "x"}, {"clear", "api_endpoint"}, {"print", "api_endpoint"}} {
		if err := configCommand(args, strings.NewReader(""), &out, &out); err == nil {
			t.Fatal(args)
		}
	}
	for _, bad := range []string{"", "https://user:private@host", "https://example.test?secret=x", "http://localhost:0", "http://a:65536", "file:///local", "https://host/#fragment"} {
		if err := configCommand([]string{"set", "api_endpoint", bad}, nil, &out, &out); err == nil || strings.Contains(err.Error(), "private") {
			t.Fatal("accepted or printed invalid endpoint")
		}
	}
	if err := configCommand([]string{"set", "--help"}, nil, &out, &out); !errors.Is(err, flag.ErrHelp) {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"api_token":"sensitive" } {}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := newAdminClient(""); err == nil || strings.Contains(err.Error(), "sensitive") {
		t.Fatal("malformed config not handled safely")
	}
	if err := configCommand([]string{"clear"}, nil, &out, &out); err != nil {
		t.Fatal(err)
	}
}
