package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestTaskDemoRunsSeeder(t *testing.T) {
	data, err := os.ReadFile("../../Taskfile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Tasks struct {
			Demo struct {
				Desc string
				Cmds []string
			}
		}
	}
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	demo := file.Tasks.Demo
	if demo.Desc == "" || len(demo.Cmds) != 1 || demo.Cmds[0] != "go run ./cmd/demo" {
		t.Fatalf("task demo must list and run the demo entrypoint, got %+v", demo)
	}
}

func TestComposeBuildsWebClientFromSource(t *testing.T) {
	data, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Services map[string]struct{ Build struct{ Context string } }
	}
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("../..", cfg.Services["supermock"].Build.Context)
	for _, file := range []string{"Dockerfile", "package-lock.json", "src/entry-client.tsx", "src/entry-server.tsx", "server.js"} {
		if info, err := os.Stat(filepath.Join(root, file)); err != nil || !info.Mode().IsRegular() {
			t.Fatalf("missing client build input %s in %s", file, root)
		}
	}
}

func TestComposePublishesOnlyOnLoopbackByDefault(t *testing.T) {
	data, err := os.ReadFile("../../docker-compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Services map[string]struct{ Ports []string }
	}
	if err = yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"api-supermock", "supermock"} {
		if len(cfg.Services[name].Ports) == 0 {
			t.Fatalf("%s has no published port", name)
		}
	}
	if db, ok := cfg.Services["postgres"]; !ok || len(db.Ports) != 0 {
		t.Fatal("PostgreSQL must stay on the internal network")
	}
	for name, service := range cfg.Services {
		for _, port := range service.Ports {
			if !strings.HasPrefix(port, "${SUPERMOCK_BIND_ADDRESS:-127.0.0.1}:") && !strings.HasPrefix(port, "127.0.0.1:") {
				t.Errorf("%s port %s is not local by default", name, port)
			}
		}
	}
}
