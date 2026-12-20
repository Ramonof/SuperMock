package config

import (
	"reflect"
	"testing"
)

func TestCORSAllowedOriginsReadFromEnvironment(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://localhost:5173,https://ui.example")
	t.Setenv("ENV", "dev")
	cfg := readEnv()
	if !reflect.DeepEqual(cfg.CORS.AllowedOrigins, []string{"http://localhost:5173", "https://ui.example"}) {
		t.Fatalf("allowed origins = %#v", cfg.CORS.AllowedOrigins)
	}
}

func TestLogRetentionDaysReadFromEnvironment(t *testing.T) {
	t.Setenv("LOG_RETENTION_DAYS", "45")
	if cfg := readEnv(); cfg.LogRetentionDays != 45 {
		t.Fatalf("LogRetentionDays=%d, want 45", cfg.LogRetentionDays)
	}
}
