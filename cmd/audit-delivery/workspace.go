package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"os/exec"
	"time"

	"SuperStub/internal/audit"
	"SuperStub/internal/domain/models"
	"SuperStub/internal/storage/postgresql"
)

// Delivery timing lives in PostgreSQL so that test requests can be serviced
// between uploads, and multiple workers share a single schedule.
func runWorkspace(ctx context.Context, store *postgresql.Storage, interval time.Duration, once bool, upload audit.Upload) error {
	var checkErr error
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 2*time.Minute)
		checked, err := store.ProcessAuditTest(attempt, upload)
		cancel()
		if err != nil {
			log.Printf("audit destination check failed: %v", err)
			checkErr = err
		} else if checked {
			log.Print("audit destination check succeeded")
		}
		attempt, cancel = context.WithTimeout(ctx, 2*time.Minute)
		n, err := store.DeliverWorkspaceAuditBatch(attempt, interval, once, upload)
		cancel()
		if err == nil && n > 0 {
			log.Printf("delivered %d workspace audit events", n)
			continue
		}
		if once {
			return errors.Join(checkErr, err)
		}
		if err != nil {
			log.Printf("workspace audit delivery failed: %v", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(3*time.Second, interval)):
		}
	}
	return ctx.Err()
}

func uploadAsRole(ctx context.Context, target models.AuditTarget, key string, body []byte) error {
	return uploadToEndpoint(ctx, target, key, body, "")
}

func uploadToEndpoint(ctx context.Context, target models.AuditTarget, key string, body []byte, endpoint string) error {
	if !target.Valid() {
		return audit.ErrAssumeRole
	}
	// Leave time in the outer transaction to persist a timeout status.
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	assume := exec.CommandContext(ctx, "aws", "sts", "assume-role", "--role-arn", target.RoleARN,
		"--role-session-name", "supermock-audit", "--output", "json")
	if endpoint != "" {
		assume.Args = append(assume.Args, "--endpoint-url", endpoint)
	}
	raw, err := assume.Output()
	var session struct {
		Credentials struct{ AccessKeyId, SecretAccessKey, SessionToken string }
	}
	if err != nil || json.Unmarshal(raw, &session) != nil {
		return audit.ErrAssumeRole
	}
	creds := session.Credentials
	if creds.AccessKeyId == "" || creds.SecretAccessKey == "" || creds.SessionToken == "" {
		return audit.ErrAssumeRole
	}
	cmd := uploadCommand(ctx, target.Bucket, key, body)
	if key == audit.TestKey {
		cmd.Args[len(cmd.Args)-1] = "text/plain"
	}
	if endpoint != "" {
		cmd.Args = append(cmd.Args, "--endpoint-url", endpoint)
	}
	// No shell interpolation, secret command arguments or fallback to the worker's own role.
	cmd.Env = append(os.Environ(), "AWS_ACCESS_KEY_ID="+creds.AccessKeyId, "AWS_SECRET_ACCESS_KEY="+creds.SecretAccessKey, "AWS_SESSION_TOKEN="+creds.SessionToken)
	if cmd.Run() != nil {
		return audit.ErrUpload
	}
	return nil
}
