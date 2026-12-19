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
	password := os.Getenv("SUPERMOCK_TEST_MSSQL_PASSWORD")
	if password == "" {
		t.Skip("requires SQL Server test fixtures")
	}
	port, err := strconv.Atoi(os.Getenv("SUPERMOCK_TEST_MSSQL_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	s := auditTestStorage(t, 72)
	ctx := context.Background()
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(make([]byte, 32)))
	cfg := dbsource.Config{Name: "inventory", Driver: "sqlserver", Host: "127.0.0.1", Port: port, Database: "inventory", Username: "reader", SSLMode: "disable"}
	if err := cfg.Test(ctx, password); err != nil {
		t.Fatal(err)
	}
	c, err := s.SaveDatabaseConnection(ctx, "", dbsource.Input{Config: cfg, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []dbsource.Table{
		{Name: "stock", ConnectionID: c.ID, Schema: "dbo", Relation: "Stock View"},
		{Name: "oversized", ConnectionID: c.ID, Schema: "dbo", Relation: "Oversized"},
	} {
		if err := s.SaveDatabaseSource(ctx, 1, table, ""); err != nil {
			t.Fatal(err)
		}
	}
	filter := func(driver string) dbsource.Selection {
		if driver != "sqlserver" {
			t.Fatal(driver)
		}
		return dbsource.Selection{Clause: " WHERE t.[id]>=@p1 ORDER BY t.[id] DESC OFFSET 1 ROWS FETCH NEXT 1 ROWS ONLY", Args: []any{"1"}}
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
	if string(raw) != `{"active":true,"id":1,"name":"box","note":null,"price":9007199254740993.05}` {
		t.Fatal(string(raw))
	}
	_, err = s.SelectDatabaseRows(ctx, 1, 1, "oversized", func(string) dbsource.Selection {
		return dbsource.Selection{Clause: " ORDER BY (SELECT NULL) OFFSET 0 ROWS FETCH NEXT 10 ROWS ONLY"}
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatal("oversized row", err)
	}
}
