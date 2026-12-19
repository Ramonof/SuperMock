package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

var errRemoteDocumentChanged = errors.New("remote document changed; reconcile the local file before restarting watch")
var errDocumentRejected = errors.New("document update returned HTTP 400; check document syntax")

type documentWatch struct {
	file                     string
	saved, pending, rejected []byte
}

func (c *adminClient) watchDocument(ctx context.Context, doc apiDocument, file string, initial []byte, stderr io.Writer) error {
	state := documentWatch{file: file, saved: initial}
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	fmt.Fprintln(stderr, "Watching", file)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			err := state.check(ctx, c, doc, stderr)
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return err
			}
		}
	}
}

// Editors may truncate, rename or temporarily unlink the file on save.
// Require two identical nonempty reads before sending a changed document.
func (s *documentWatch) check(ctx context.Context, c *adminClient, doc apiDocument, stderr io.Writer) error {
	data, err := readSyncFile(s.file, documentLimit)
	if errors.Is(err, os.ErrNotExist) {
		s.pending = nil
		return nil
	}
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 || bytes.Equal(data, s.saved) || bytes.Equal(data, s.rejected) {
		s.pending = nil
		return nil
	}
	if !bytes.Equal(data, s.pending) {
		s.pending = data
		return nil
	}
	s.pending = nil
	err = c.pushDocument(ctx, doc, data, s.saved)
	if errors.Is(err, errDocumentRejected) {
		s.rejected = data
		fmt.Fprintln(stderr, "Server rejected document; waiting for the next edit")
		return nil
	}
	if err != nil {
		return err
	}
	s.saved = data
	s.rejected = nil
	fmt.Fprintln(stderr, "Updated", s.file)
	return nil
}
