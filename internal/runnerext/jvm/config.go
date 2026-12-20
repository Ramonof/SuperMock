// Package jvm locates and starts operator-provided WireMock extensions.
package jvm

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type Config struct {
	java, core string
	jars       []string
}

// Discover never executes code. The core path must be supplied explicitly
// by the operator, never through a downloaded manifest or a mode change.
func Discover(core, dir string) (*Config, error) {
	path, err := filepath.Abs(core)
	if err != nil || strings.ContainsAny(path, "*"+string(os.PathListSeparator)) || !regularJar(path) {
		return nil, errors.New("expected a WireMock Standalone JAR")
	}
	root, err := os.Lstat(dir)
	if err != nil || !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("expected a local extensions directory beside the manifest")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	cfg := &Config{core: path}
	for _, entry := range entries {
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".jar") {
			continue
		}
		jar, err := filepath.Abs(filepath.Join(dir, entry.Name()))
		if err != nil || !regularJar(jar) {
			return nil, errors.New("expected regular extension JAR files")
		}
		cfg.jars = append(cfg.jars, jar)
	}
	if len(cfg.jars) == 0 {
		return nil, errors.New("no JAR files found in extensions directory")
	}
	java := "java"
	if runtime.GOOS == "windows" {
		java += ".exe"
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		if !filepath.IsAbs(home) {
			return nil, errors.New("expected an absolute JAVA_HOME")
		}
		java = filepath.Join(home, "bin", java)
	}
	cfg.java, err = exec.LookPath(java)
	if err != nil {
		return nil, errors.New("extensions require a JDK 17+ installation in JAVA_HOME or PATH")
	}
	return cfg, nil
}

func regularJar(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && strings.EqualFold(filepath.Ext(path), ".jar")
}

func (cfg *Config) Command(ctx context.Context, dir, source string, options ...string) *exec.Cmd {
	args := append(options, "--class-path", cfg.core, source)
	cmd := exec.CommandContext(ctx, cfg.java, append(args, cfg.jars...)...)
	cmd.Dir = dir
	// Do not inherit API tokens, JVM injection options or a user classpath.
	cmd.Env = []string{}
	for _, name := range []string{"SystemRoot", "TEMP", "TMP", "TMPDIR", "LANG", "TZ"} {
		if value, ok := os.LookupEnv(name); ok {
			cmd.Env = append(cmd.Env, name+"="+value)
		}
	}
	return cmd
}
