package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"regexp"
	"syscall"
	"time"

	"SuperStub/internal/storage/postgresql"
)

func main() {
	project := flag.Int("project", 0, "project ID to export")
	bucket := flag.String("bucket", "", "destination S3 bucket name")
	interval := flag.Duration("interval", 10*time.Minute, "time between delivery attempts")
	once := flag.Bool("once", false, "drain available events and exit")
	flag.Parse()
	if *project < 1 || !regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`).MatchString(*bucket) || *interval <= 0 {
		log.Fatal("provide a positive project ID, S3 bucket name and positive interval")
	}
	if _, err := exec.LookPath("aws"); err != nil {
		log.Fatal("install AWS CLI and make aws available on PATH")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *project, *bucket, *interval, *once); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, project int, bucket string, interval time.Duration, once bool) error {
	// lib/pq reads the operator's standard PG* environment variables.
	store, err := postgresql.New(os.Getenv("SUPERMOCK_AUDIT_DATABASE_URL"))
	if err != nil {
		return errors.New("could not connect to the audit database; check PostgreSQL connection settings")
	}
	defer store.Close()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 2*time.Minute)
		count, err := store.DeliverAuditBatch(attempt, project, bucket, func(ctx context.Context, key string, body []byte) error {
			cmd := uploadCommand(ctx, bucket, key, body)
			cmd.Stderr = os.Stderr
			return cmd.Run()
		})
		cancel()
		if err == nil && count > 0 {
			log.Printf("delivered %d audit events for project %d", count, project)
			continue
		}
		if once {
			return err
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("audit delivery failed: %v", err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
	return ctx.Err()
}

func uploadCommand(ctx context.Context, bucket, key string, body []byte) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "aws", "s3", "cp", "-", fmt.Sprintf("s3://%s/%s", bucket, key),
		"--only-show-errors", "--content-type", "application/x-ndjson")
	cmd.Stdin = bytes.NewReader(body)
	return cmd
}
