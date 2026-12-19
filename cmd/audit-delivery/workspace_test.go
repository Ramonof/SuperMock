package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
)

func TestAuditModes(t *testing.T) {
	if !validOptions(true, 0, "", time.Minute) || !validOptions(false, 42, "bucket", time.Minute) ||
		validOptions(true, 1, "", time.Minute) || validOptions(true, 0, "bucket", time.Minute) ||
		validOptions(false, 0, "bucket", time.Minute) || validOptions(true, 0, "", 0) {
		t.Fatal("unexpected option validation")
	}
}

func TestWorkspaceRoleUploadToLocalEndpoint(t *testing.T) {
	configureLocalAWS(t)
	target := models.AuditTarget{Bucket: "audit-example", RoleARN: "arn:aws:iam::123456789012:role/team/audit"}
	var writes atomic.Int32
	var fail atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			if r.FormValue("Action") != "AssumeRole" || r.FormValue("RoleArn") != target.RoleARN || !strings.Contains(r.Header.Get("Authorization"), "Credential=test/") {
				t.Error("wrong STS request")
				w.WriteHeader(400)
				return
			}
			w.Header().Set("Content-Type", "text/xml")
			if fail.Load() {
				w.WriteHeader(403)
				return
			}
			_, _ = io.WriteString(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult><Credentials>
    <AccessKeyId>local-temporary-key</AccessKeyId><SecretAccessKey>local-secret</SecretAccessKey><SessionToken>local-session</SessionToken>
    <Expiration>2030-01-01T00:00:00Z</Expiration></Credentials></AssumeRoleResult></AssumeRoleResponse>`)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "PUT" || r.URL.Path != "/audit-example/"+audit.TestKey ||
			!strings.Contains(r.Header.Get("Authorization"), "Credential=local-temporary-key/") ||
			r.Header.Get("X-Amz-Security-Token") != "local-session" || string(data) != "test-body" || r.Header.Get("Content-Type") != "text/plain" {
			t.Error("expected the temporary role session and the exact test object")
			w.WriteHeader(400)
			return
		}
		writes.Add(1)
		w.Header().Set("ETag", `"local"`)
	}))
	defer server.Close()
	send := func() error {
		return uploadToEndpoint(context.Background(), target, audit.TestKey, []byte("test-body"), server.URL)
	}
	if err := send(); err != nil || writes.Load() != 1 {
		t.Fatal(err, writes.Load())
	}
	fail.Store(true)
	if err := send(); !errors.Is(err, audit.ErrAssumeRole) || writes.Load() != 1 {
		t.Fatal("failed STS must never fall back to operator credentials", err)
	}
}
