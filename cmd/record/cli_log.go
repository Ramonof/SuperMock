package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Log only allowlisted command names and execution metadata. Arguments,
// environment, I/O and error text may all contain credentials.
type cliEvent struct {
	Time       time.Time `json:"time"`
	Command    string    `json:"command"`
	Result     string    `json:"result"`
	DurationMS int64     `json:"durationMs"`
}

func cliLogCommand(args []string) string {
	if len(args) == 0 {
		if mode, err := runnerMode(); err == nil && mode != "" {
			return mode
		}
		return "record"
	}
	_, n := cliPath(args)
	if n > 0 {
		return strings.Join(args[:n], " ")
	}
	switch args[0] {
	case "-h", "--help":
		return "help"
	case "-V", "--version":
		return "version"
	case "many":
		return "record-many"
	}
	return "record"
}

func cliLogDirectory() (string, error) {
	if dir := strings.TrimSpace(os.Getenv("WMC_LOG_DIR")); dir != "" {
		return dir, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "supermock", "logs"), nil
}

func (e cliEvent) appendTo(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "supermock-"+e.Time.UTC().Format("2006-01-02")+".jsonl")
	// Refuse symlinks and special files, and recheck the open handle.
	var info os.FileInfo
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		info, err = os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("invalid CLI log file")
		}
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	}
	if err != nil {
		return err
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || info != nil && !os.SameFile(info, actual) {
		f.Close()
		return errors.New("CLI log file changed")
	}
	return errors.Join(json.NewEncoder(f).Encode(e), f.Close())
}

func invokeCLI(args []string, out, diag io.Writer) error {
	start := time.Now()
	command := cliLogCommand(args)
	err := runCommand(args, out, diag)
	event := cliEvent{Time: start.UTC(), Command: command, Result: "success", DurationMS: time.Since(start).Milliseconds()}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		event.Result = "error"
	}
	dir, dirErr := cliLogDirectory()
	if dirErr != nil || event.appendTo(dir) != nil {
		if strings.TrimSpace(os.Getenv("WMC_LOG_DIR")) != "" {
			fmt.Fprintln(diag, "Warning: could not write the CLI log. Check WMC_LOG_DIR.")
		}
	}
	return err
}
