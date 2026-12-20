package postgresql

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
)

func TestSQLServerLiveView(t *testing.T) {
	checkExternalView(t, 72, "MSSQL", "sqlserver", "inventory", "dbo", " WHERE t.[id]>=@p1 ORDER BY t.[id] DESC OFFSET 1 ROWS FETCH NEXT 1 ROWS ONLY", " ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY", `{"active":true,"id":1,"name":"box","note":null,"price":9007199254740993.05}`)
}

func TestOracleLiveView(t *testing.T) {
	checkExternalView(t, 73, "ORACLE", "oracle", "FREEPDB1", "READER", ` WHERE t."id">=:1 ORDER BY t."id" DESC OFFSET 1 ROWS FETCH NEXT 1 ROWS ONLY`, " FETCH FIRST 10 ROWS ONLY", `{"id":1,"name":"box","note":null,"price":9007199254740993.05}`)
}

func checkExternalView(t *testing.T, version int, env, engine, database, schema, page, preview, expected string) {
	t.Helper()
	password := os.Getenv("SUPERMOCK_TEST_" + env + "_PASSWORD")
	if password == "" {
		t.Skip("requires " + engine + " test fixtures")
	}
	port, err := strconv.Atoi(os.Getenv("SUPERMOCK_TEST_" + env + "_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	s := auditTestStorage(t, version)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	cfg := dbsource.Config{Name: "inventory", Driver: engine, Host: "127.0.0.1", Port: port, Database: database, Username: "reader", SSLMode: "disable"}
	if err := cfg.Test(ctx, password); err != nil {
		t.Fatal(err)
	}
	c, err := s.SaveDatabaseConnection(ctx, "", dbsource.Input{Config: cfg, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []dbsource.Table{
		{Name: "stock", ConnectionID: c.ID, Schema: schema, Relation: "Stock View"},
		{Name: "oversized", ConnectionID: c.ID, Schema: schema, Relation: "Oversized"},
	} {
		if err := s.SaveDatabaseSource(ctx, 1, table, ""); err != nil {
			t.Fatal(err)
		}
	}
	filter := func(driver, _ string) dbsource.Selection {
		if driver != engine {
			t.Fatal(driver)
		}
		return dbsource.Selection{Clause: page, Args: []any{"1"}}
	}
	data, err := s.SelectDatabaseRows(ctx, 1, 1, "stock", filter)
	if err != nil || len(data.Rows) != 1 {
		t.Fatal(err, len(data.Rows))
	}
	obj := map[string]any{}
	for i, cell := range data.Rows[0] {
		obj[data.Columns[i]] = data.Cell(i, cell).JSON()
	}
	raw, _ := json.Marshal(obj)
	if string(raw) != expected {
		t.Fatal(string(raw))
	}
	_, err = s.SelectDatabaseRows(ctx, 1, 1, "oversized", func(string, string) dbsource.Selection {
		return dbsource.Selection{Clause: preview}
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal("oversized row", err)
	}
}
