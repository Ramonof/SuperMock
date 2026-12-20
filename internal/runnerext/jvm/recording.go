package jvm

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

//go:embed RecordingHost.java
var recordingSource []byte

var activeRecordings = make(chan struct{}, 2)
var errTransform = errors.New("WireMock recording transformer failed")

type limitedOutput struct{ buf bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if len(p) > (32<<20)-b.buf.Len() {
		return 0, errTransform
	}
	return b.buf.Write(p)
}

// Transform runs the configured SPI providers once per recording or snapshot.
// The payload travels over pipes and is never passed as command-line arguments.
func (cfg *Config) Transform(ctx context.Context, names []string, params map[string]json.RawMessage, mappings []json.RawMessage) ([]json.RawMessage, error) {
	if len(mappings) == 0 {
		return mappings, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case activeRecordings <- struct{}{}:
		defer func() { <-activeRecordings }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "supermock-recording-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := filepath.Join(dir, "RecordingHost.java")
	if err = os.WriteFile(source, recordingSource, 0600); err != nil {
		return nil, err
	}
	if names == nil {
		names = []string{}
	}
	if params == nil {
		params = map[string]json.RawMessage{}
	}
	var in bytes.Buffer
	enc := json.NewEncoder(&in)
	if enc.Encode(names) != nil || enc.Encode(params) != nil {
		return nil, errTransform
	}
	for _, mapping := range mappings {
		if enc.Encode(mapping) != nil {
			return nil, errTransform
		}
	}
	var out limitedOutput
	cmd := cfg.Command(ctx, dir, source, "-Xmx256m", "-Dfile.encoding=UTF-8")
	cmd.Stdin = &in
	cmd.Stdout = &out
	cmd.WaitDelay = 2 * time.Second
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errTransform
	}
	var result []json.RawMessage
	if json.Unmarshal(out.buf.Bytes(), &result) != nil || len(result) != len(mappings) {
		return nil, errTransform
	}
	return result, nil
}
