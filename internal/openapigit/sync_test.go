package openapigit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSynchronizeSingleFileOverSSH(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, dir := testRepository(t)
	write := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		gitTest(t, dir, "add", "--", file)
		gitTest(t, dir, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "-m", "external edit")
	}
	write("README.md", "keep me")
	prepare := func(local string, push bool, confirm string) *Transfer {
		t.Helper()
		tx, err := Prepare(ctx, 7, s, local, push, confirm)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(tx.Close)
		return tx
	}
	if _, err := Prepare(ctx, 7, s, "", false, ""); !errors.Is(err, ErrFile) {
		t.Fatal(err)
	}
	tx := prepare("first", true, "")
	if err := tx.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, dir, "show", "HEAD:"+s.File) != "first" || gitTest(t, dir, "show", "HEAD:README.md") != "keep me" {
		t.Fatal("incorrect commit")
	}
	s.SyncedDigest = tx.Digest
	head := gitTest(t, dir, "rev-parse", "HEAD")
	if err := prepare("first", true, "").Push(ctx); err != nil || gitTest(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("redundant commit", err)
	}
	pending := prepare("second", true, "")
	write(s.File, "external")
	if err := pending.Push(ctx); !errors.Is(err, ErrPush) {
		t.Fatal("overwrote concurrent remote edit", err)
	}
	pulled := prepare("first", false, "")
	if pulled.Document != "external" {
		t.Fatal("missing remote edit")
	}
	var pushConflict, pullConflict *Conflict
	if _, err := Prepare(ctx, 7, s, "second", true, ""); !errors.As(err, &pushConflict) {
		t.Fatal("expected push conflict", err)
	}
	if _, err := Prepare(ctx, 7, s, "second", false, ""); !errors.As(err, &pullConflict) {
		t.Fatal("expected pull conflict", err)
	}
	if got := prepare("second", false, pullConflict.Token).Document; got != "external" {
		t.Fatal(got)
	}
	if err := prepare("second", true, pushConflict.Token).Push(ctx); err != nil {
		t.Fatal(err)
	}
	if gitTest(t, dir, "show", "HEAD:"+s.File) != "second" || gitTest(t, dir, "show", "HEAD^:"+s.File) != "external" {
		t.Fatal("history was not preserved")
	}
	write(s.File, "third")
	if _, err := Prepare(ctx, 7, s, "second", true, pushConflict.Token); !errors.As(err, &pushConflict) {
		t.Fatal("confirmation reused", err)
	}
}
