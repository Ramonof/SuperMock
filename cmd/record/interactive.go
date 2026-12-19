package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"SuperStub/internal/domain/models"
)

type interactiveRecording struct {
	config string
	policy duplicatePolicy
	lines  <-chan string
	prompt io.Writer
}

func runInteractive(parent context.Context, o options, input io.Reader, stdout, stderr io.Writer) error {
	ctx, stop := context.WithCancel(parent)
	defer stop()
	lines := make(chan string)
	done := make(chan struct{})
	defer close(done)
	o.interactive.lines, o.interactive.prompt = lines, stderr
	fmt.Fprintln(stderr, "Press Enter or Ctrl+C to stop, then select a local service.")
	// One reader owns stdin for both the stop key and the destination menu.
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(input)
		for scanner.Scan() {
			if ctx.Err() == nil {
				stop()
				continue
			}
			select {
			case lines <- strings.TrimSpace(scanner.Text()):
			case <-done:
				return
			}
		}
		stop()
	}()
	return run(ctx, []options{o}, stdout, stderr)
}

func (r *interactiveRecording) choose() (localServiceRef, string, error) {
	ref := localServiceRef{config: r.config, assignPort: true}
	var manifest recorderManifest
	data, err := readSyncFile(r.config, 4<<20)
	if err == nil {
		if err = decodeRecorderYAML(r.config, data, &manifest); err != nil {
			return ref, "", err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ref, "", err
	}
	var names []string
	for name, service := range manifest.Services {
		switch strings.ToLower(service.Type) {
		case "", "http", "rest", "graphql", "unstructured":
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for i, name := range names {
		fmt.Fprintf(r.prompt, "%d. %q\n", i+1, name)
	}
	fmt.Fprintln(r.prompt, "0. Create a local service")
	for {
		fmt.Fprint(r.prompt, "Choose a service number (q to cancel): ")
		line, open := <-r.lines
		if !open || line == "q" {
			return ref, "", errors.New("local service selection cancelled")
		}
		n, err := strconv.Atoi(line)
		if err != nil || n < 0 || n > len(names) {
			continue
		}
		if n > 0 {
			ref.key = names[n-1]
			dir, err := pullDirectory(r.config, ref.key, manifest.Services[ref.key].Path)
			return ref, dir, err
		}
		fmt.Fprint(r.prompt, "New service key: ")
		key, open := <-r.lines
		if !open {
			return ref, "", errors.New("missing new service key")
		}
		if !models.ValidProfileName(key) || len(key) > 100 {
			fmt.Fprintln(r.prompt, "Use 1–100 letters, digits, hyphens or underscores, starting with a letter or digit.")
			continue
		}
		if _, exists := manifest.Services[key]; exists {
			fmt.Fprintln(r.prompt, "That service key is already in use.")
			continue
		}
		dir, err := pullDirectory(r.config, key, "")
		if err != nil {
			return ref, "", err
		}
		if _, err = os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
			fmt.Fprintln(r.prompt, "That directory is already in use.")
			continue
		}
		ref.key, ref.create = key, true
		return ref, dir, nil
	}
}

// Called once after listeners have drained. A cancelled menu or write failure
// returns to recordingBatch.flush, which saves private recovery files.
func (r *interactiveRecording) save(_ context.Context, name string, data []byte) error {
	if r.lines == nil {
		return errors.New("interactive service selection unavailable")
	}
	ref, dir, err := r.choose()
	if err != nil {
		return err
	}
	sink, err := ref.prepare(dir, r.policy)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err = sink(ctx, name, data); err != nil {
		return err
	}
	fmt.Fprintf(r.prompt, "Saved recordings in %s\n", filepath.Join(dir, "stub-mappings.yaml"))
	return nil
}
