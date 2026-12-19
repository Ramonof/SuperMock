package main

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlaybackWatchCreateReplaceAndRecover(t *testing.T) {
	dir := t.TempDir()
	writePlayback(t, dir, "wiremock.yaml", "services:\n  orders: {port: -1}\n")
	if cfg, err := parsePlayback([]string{"-w"}, io.Discard); err != nil || !cfg.watch {
		t.Fatal(cfg, err)
	}
	base := startPlayback(t, 1, "--wiremock-dir", dir, "--watch")["orders"]
	const file = "orders/stub-mappings.yaml"
	playbackRequest(t, "GET", base+"/", "", 404)
	waitBody := func(want string) {
		t.Helper()
		var got []byte
		for until := time.Now().Add(5 * time.Second); time.Now().Before(until); {
			res, err := (&http.Client{Timeout: time.Second}).Get(base + "/")
			if err != nil {
				t.Fatal(err)
			}
			got, err = io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode == 200 && string(got) == want {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatalf("wanted %s, got %s", want, got)
	}
	writePlayback(t, dir, file, playbackBody("first"))
	waitBody("first")
	writePlayback(t, dir, file, "mappings: [")
	time.Sleep(650 * time.Millisecond)
	if got := playbackRequest(t, "GET", base+"/", "", 200); got != "first" {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(dir, file)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(650 * time.Millisecond)
	if got := playbackRequest(t, "GET", base+"/", "", 200); got != "first" {
		t.Fatal(got)
	}
	writePlayback(t, dir, "orders/swap", strings.Replace(playbackBody("first"), "first", "other", 1))
	if err := os.Rename(filepath.Join(dir, "orders/swap"), filepath.Join(dir, file)); err != nil {
		t.Fatal(err)
	}
	waitBody("other")
}
