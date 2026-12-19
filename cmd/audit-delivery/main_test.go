package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestUploadReceivesExactObjectAndBytes(t *testing.T) {
	body := "{\"eventId\":\"one\"}\n{\"eventId\":\"two\"}\n"
	cmd := uploadCommand(context.Background(), "audit-example", "2026-01/02/batch.json", []byte(body))
	want := []string{"s3", "cp", "-", "s3://audit-example/2026-01/02/batch.json", "--only-show-errors", "--content-type", "application/x-ndjson"}
	got, err := io.ReadAll(cmd.Stdin)
	if err != nil || string(got) != body || !slices.Equal(cmd.Args[1:], want) {
		t.Fatal(cmd.Args, string(got), err)
	}
}

func configureLocalAWS(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("aws"); err != nil {
		t.Skip("AWS CLI is required for the local S3 transport integration test")
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")
	t.Setenv("AWS_SESSION_TOKEN", "")
	t.Setenv("AWS_DEFAULT_REGION", "us-east-1")
	config := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(config, []byte("[default]\nregion = us-east-1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AWS_CONFIG_FILE", config)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", t.TempDir()+"/credentials")
	t.Setenv("AWS_PROFILE", "default")
	t.Setenv("AWS_REQUEST_CHECKSUM_CALCULATION", "when_required")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
}

func TestAWSCLIUploadToLocalEndpoint(t *testing.T) {
	configureLocalAWS(t)
	body := "{\"action\":\"CREATE\"}\n"
	uploads := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "PUT" || r.URL.Path != "/audit-example/2026-01/02/test.json" ||
			!strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || r.Header.Get("Content-Type") != "application/x-ndjson" {
			http.Error(w, fmt.Sprintf("unexpected object request %v %s %s", err, r.Method, r.URL.Path), 400)
			return
		}
		uploads <- string(data)
		w.Header().Set("ETag", `"example"`)
	}))
	defer server.Close()
	cmd := uploadCommand(context.Background(), "audit-example", "2026-01/02/test.json", []byte(body))
	cmd.Args = append(cmd.Args, "--endpoint-url", server.URL)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("AWS CLI: %v: %s", err, output)
	}
	select {
	case got := <-uploads:
		if got != body {
			t.Fatalf("uploaded %q, want %q", got, body)
		}
	default:
		t.Fatal("no PUT received")
	}
}
