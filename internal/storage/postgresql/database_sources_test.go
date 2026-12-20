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
	"SuperStub/internal/domain/models"
)

func externalPostgresFixture(t *testing.T, s *Storage) (dbsource.Connection, string) {
	t.Helper()
	u, err := url.Parse(os.Getenv("SUPERMOCK_TEST_DATABASE_URL"))
	if err != nil || u.User == nil || u.Hostname() == "" {
		t.Skip("requires TCP test database URL")
	}
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32)))
	port := 5432
	if u.Port() != "" {
		port, err = strconv.Atoi(u.Port())
		if err != nil {
			t.Fatal("invalid TCP port")
		}
	}
	pw, _ := u.User.Password()
	input := dbsource.Input{Config: dbsource.Config{Name: "external", Driver: "postgresql", Host: u.Hostname(), Port: port, Database: strings.TrimPrefix(u.Path, "/"), Username: u.User.Username(), SSLMode: u.Query().Get("sslmode")}, Password: pw}
	c, err := s.SaveDatabaseConnection(ctx, "", input)
	if err != nil {
		t.Fatal(err)
	}
	var schema string
	if err = s.db.Get(&schema, "SELECT current_schema()"); err != nil {
		t.Fatal(err)
	}
	return c, schema
}

func TestExternalDatabaseSourceReadsLiveView(t *testing.T) {
	s := auditTestStorage(t, 75)
	ctx := context.Background()
	c, schema := externalPostgresFixture(t, s)
	_, err := s.db.Exec(`CREATE TABLE stock(id bigint,price numeric,note text,doc jsonb);
        INSERT INTO stock VALUES(1,9007199254740993.05,NULL,'{"ok":true}'),(2,3.25,'','[]');
        CREATE VIEW "Live Stock" AS SELECT * FROM stock`)
	if err != nil {
		t.Fatal(err)
	}
	table := dbsource.Table{Name: "stock", ConnectionID: c.ID, Schema: schema, Relation: "Live Stock"}
	if err = s.SaveDatabaseSource(ctx, 1, table, ""); err != nil {
		t.Fatal(err)
	}
	if err = s.SaveDatabaseSource(ctx, 1, table, ""); !errors.Is(err, dbsource.ErrSourceExists) {
		t.Fatal(err)
	}
	if err = s.DeleteDatabaseConnection(ctx, c.ID); !errors.Is(err, dbsource.ErrConnectionUsed) {
		t.Fatal(err)
	}
	filter := func(string, string) dbsource.Selection {
		return dbsource.Selection{Clause: ` WHERE "id" >= $1 ORDER BY "id" LIMIT 10`, Args: []any{"1"}}
	}
	entries, err := s.AccessibleSources(ctx, 0, true, 0)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	if _, err := s.SelectDatabaseRows(models.WithSourceScope(ctx, entries[0].ID+1), 1, 1, "stock", filter); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("wrong source scope", err)
	}
	data, err := s.SelectDatabaseRows(models.WithSourceScope(ctx, entries[0].ID), 1, 1, "stock", filter)
	if err != nil || len(data.Rows) != 2 {
		t.Fatal("selection failed", err)
	}
	results := []map[string]any{}
	for _, row := range data.Rows {
		values := map[string]any{}
		for i, raw := range row {
			values[data.Columns[i]] = data.Cell(i, raw).JSON()
		}
		results = append(results, values)
	}
	j, _ := json.Marshal(results)
	if string(j) != `[{"doc":{"ok":true},"id":1,"note":null,"price":9007199254740993.05},{"doc":[],"id":2,"note":"","price":3.25}]` {
		t.Fatal(string(j))
	}
	if _, err = s.SelectDatabaseRows(ctx, 2, 2, "stock", filter); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("cross-project read", err)
	}
	if _, err = s.db.Exec("DELETE FROM stock WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	data, err = s.SelectDatabaseRows(ctx, 1, 1, "stock", filter)
	if err != nil || len(data.Rows) != 1 {
		t.Fatal("stale selection", err)
	}
	if _, err = s.db.Exec("INSERT INTO projects(name) VALUES ('recipient'),('uninvited')"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.SetDatabaseSourceShare(ctx, 1, "stock", 2, true); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListSharedDatabaseSources(ctx, 2)
	if err != nil || len(list) != 1 || list[0] != (dbsource.SharedTable{SourceProjectID: 1, Name: "stock", Driver: "postgresql"}) {
		t.Fatal(list, err)
	}
	if _, err = s.SelectDatabaseRows(ctx, 3, 1, "stock", filter); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("uninvited", err)
	}
	data, err = s.SelectDatabaseRows(ctx, 2, 1, "stock", filter)
	if err != nil || len(data.Rows) != 1 {
		t.Fatal("shared live view", err)
	}
	if _, err = s.db.Exec("DELETE FROM stock"); err != nil {
		t.Fatal(err)
	}
	data, err = s.SelectDatabaseRows(ctx, 2, 1, "stock", filter)
	if err != nil || len(data.Rows) != 0 {
		t.Fatal("stale shared view", err)
	}
	for range 2 {
		if err = s.SetDatabaseSourceShare(ctx, 1, "stock", 2, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.SelectDatabaseRows(ctx, 2, 1, "stock", filter); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("revoked", err)
	}
	if err = s.SetDatabaseSourceShare(ctx, 1, "stock", 2, true); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteDatabaseSource(ctx, 1, "stock"); err != nil {
		t.Fatal(err)
	}
	if list, err = s.ListSharedDatabaseSources(ctx, 2); err != nil || len(list) != 0 {
		t.Fatal("dangling share", list, err)
	}
	if err = s.DeleteDatabaseConnection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
}
