package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
)

func TestExternalDatabaseConnectionLifecycle(t *testing.T) {
	s := auditTestStorage(t, 57)
	ctx := context.Background()
	password := "example-test-password"
	input := dbsource.Input{Config: dbsource.Config{Name: "External test", Driver: "postgresql", Host: "localhost", Port: 5432, Database: "test_data", Username: "reader"}, Password: password}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", "")
	if _, err := s.SaveDatabaseConnection(ctx, "", input); !errors.Is(err, dbsource.ErrKey) {
		t.Fatal("missing key accepted", err)
	}
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	c, err := s.SaveDatabaseConnection(ctx, "", input)
	if err != nil || !dbsource.ValidID(c.ID) {
		t.Fatal("save failed", err)
	}
	byID, err := s.DatabaseConnection(ctx, c.ID)
	if err != nil || byID != c {
		t.Fatal(byID, err)
	}
	matches, total, err := s.DatabaseConnectionPage(ctx, "teST", 1, 0)
	if err != nil || total != 1 || len(matches) != 1 || matches[0] != c {
		t.Fatal(matches, total, err)
	}
	matches, total, err = s.DatabaseConnectionPage(ctx, "teST", 1, 1)
	if err != nil || total != 1 || matches == nil || len(matches) != 0 {
		t.Fatal(matches, total, err)
	}
	matches, total, err = s.DatabaseConnectionPage(ctx, "%", 1, 0)
	if err != nil || total != 0 || len(matches) != 0 {
		t.Fatal(matches, total, err)
	}
	var envelope []byte
	if err = s.db.Get(&envelope, "SELECT password_envelope FROM external_database_connections WHERE id=$1", c.ID); err != nil {
		t.Fatal(err)
	}
	if len(envelope) < 28 || bytes.Contains(envelope, []byte(password)) {
		t.Fatal("credential was not encrypted")
	}
	plain, err := dbsource.OpenPassword(c.ID, envelope)
	if err != nil || plain != password {
		t.Fatal("credential did not round trip")
	}
	if _, err = dbsource.OpenPassword("different", envelope); err == nil {
		t.Fatal("credential accepted under another identity")
	}
	if _, err = s.SaveDatabaseConnection(ctx, "", input); !errors.Is(err, dbsource.ErrConnectionName) {
		t.Fatal(err)
	}
	newHost, newName := "other.test", "patch-rename"
	if _, err = s.PatchDatabaseConnection(ctx, c.ID, dbsource.Patch{Host: &newHost}); !errors.Is(err, dbsource.ErrPasswordRequired) {
		t.Fatal(err)
	}
	renamed, err := s.PatchDatabaseConnection(ctx, c.ID, dbsource.Patch{Name: &newName})
	if err != nil || renamed.Name != newName || renamed.Host != c.Host {
		t.Fatal(renamed, err)
	}
	var unchanged []byte
	if err = s.db.Get(&unchanged, "SELECT password_envelope FROM external_database_connections WHERE id=$1", c.ID); err != nil || !bytes.Equal(envelope, unchanged) {
		t.Fatal("rename changed credentials", err)
	}
	rotated := "replaced-in-patch"
	if _, err = s.PatchDatabaseConnection(ctx, c.ID, dbsource.Patch{Password: &rotated}); err != nil {
		t.Fatal(err)
	}
	if err = s.db.Get(&envelope, "SELECT password_envelope FROM external_database_connections WHERE id=$1", c.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := dbsource.OpenPassword(c.ID, envelope); err != nil || got != rotated {
		t.Fatal("password rotation failed")
	}
	input.Name = "Renamed"
	input.Password = ""
	if _, err = s.SaveDatabaseConnection(ctx, c.ID, input); err != nil {
		t.Fatal(err)
	}
	input.Host = "new.example"
	if _, err = s.SaveDatabaseConnection(ctx, c.ID, input); !errors.Is(err, dbsource.ErrPasswordRequired) {
		t.Fatal("credential reused for a new host", err)
	}
	list, err := s.DatabaseConnections(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "Renamed" || list[0].Host != c.Host {
		t.Fatal("unexpected list", err)
	}
	payload, _ := json.Marshal(list)
	if bytes.Contains(payload, []byte(password)) || bytes.Contains(payload, []byte("password")) {
		t.Fatal("metadata exposed credential")
	}
	input.Password = "replacement"
	if _, err = s.SaveDatabaseConnection(ctx, c.ID, input); err != nil {
		t.Fatal(err)
	}
	if err = s.db.Get(&envelope, "SELECT password_envelope FROM external_database_connections WHERE id=$1", c.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := dbsource.OpenPassword(c.ID, envelope); err != nil || got != "replacement" {
		t.Fatal("password update failed")
	}
	if err = s.DeleteDatabaseConnection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteDatabaseConnection(ctx, c.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

func TestExternalPostgresConnectionProbe(t *testing.T) {
	raw := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("requires test PostgreSQL")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Hostname() == "" || u.User == nil {
		t.Skip("connection probe requires a TCP PostgreSQL test URL")
	}
	pw, _ := u.User.Password()
	port := 5432
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			t.Fatal("invalid test port")
		}
	}
	cfg := dbsource.Config{Name: "probe", Driver: "postgresql", Host: u.Hostname(), Port: port, Username: u.User.Username(), Database: strings.TrimPrefix(u.Path, "/"), SSLMode: u.Query().Get("sslmode")}
	if err = cfg.Test(context.Background(), pw); err != nil {
		t.Fatal("test database probe failed")
	}
}
