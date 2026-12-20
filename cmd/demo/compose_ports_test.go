package main

import (
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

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
