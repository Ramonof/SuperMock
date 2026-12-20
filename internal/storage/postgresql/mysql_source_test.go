package postgresql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"SuperStub/internal/dbsource"
)

func TestExternalMySQLLiveSource(t *testing.T) {
	password := os.Getenv("SUPERMOCK_TEST_MYSQL_PASSWORD")
	if password == "" {
		t.Skip("requires a disposable MySQL stock database with a reader test account")
	}
	port, err := strconv.Atoi(os.Getenv("SUPERMOCK_TEST_MYSQL_PORT"))
	if err != nil {
		t.Fatal(err)
	}
	s := auditTestStorage(t, 61)
	t.Setenv("SUPERMOCK_DB_CONNECTION_KEY", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	cfg := dbsource.Config{Name: "mysql", Driver: "mysql", Host: "127.0.0.1", Port: port, Username: "reader", Database: "stock", SSLMode: "disable"}
	ctx := context.Background()
	if err := cfg.Test(ctx, password); err != nil {
		t.Fatal("ping", err)
	}
	verified := cfg
	verified.SSLMode = "verify-full"
	if err := verified.Test(ctx, password); err == nil {
		t.Fatal("unexpected trust of the disposable server certificate")
	}
	db, err := cfg.Open(password)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	table := fmt.Sprintf("orders_%d", time.Now().UnixNano())
	view := strings.Repeat("v", 64-len(table)) + table
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE " + table + " (id BIGINT UNSIGNED, price DECIMAL(22,2), note VARCHAR(40), doc JSON, bits BIT(4), payload VARBINARY(9), `odd``field` TEXT)")
	defer db.Exec("DROP TABLE " + table)
	exec("INSERT INTO " + table + " VALUES (18446744073709551615,9007199254740993.05,NULL,JSON_OBJECT('ok',true),b'101',X'FF0061','pen'),(7,1.25,'',JSON_ARRAY(),NULL,NULL,'pen')")
	exec("CREATE VIEW " + view + " AS SELECT * FROM " + table)
	defer db.Exec("DROP VIEW " + view)
	c, err := s.SaveDatabaseConnection(ctx, "", dbsource.Input{Config: cfg, Password: password})
	if err != nil {
		t.Fatal(err)
	}
	binding := dbsource.Table{Name: "orders", ConnectionID: c.ID, Schema: "stock", Relation: view}
	if err := s.SaveDatabaseSource(ctx, 1, binding, ""); err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListDatabaseSources(ctx, 1)
	if err != nil || len(listed) != 1 || listed[0].Driver != "mysql" {
		t.Fatal(listed, err)
	}
	filter := func(driver, _ string) dbsource.Selection {
		if driver != "mysql" {
			t.Fatalf("unexpected driver %s", driver)
		}
		return dbsource.Selection{Clause: " WHERE `odd``field` = ? ORDER BY id DESC LIMIT 10", Args: []any{"pen"}}
	}
	rows, err := s.SelectDatabaseRows(ctx, 1, 1, "orders", filter)
	if err != nil || len(rows.Rows) != 2 {
		t.Fatal(rows, err)
	}
	record := map[string]any{}
	for i, cell := range rows.Rows[0] {
		record[rows.Columns[i]] = rows.Cell(i, cell).JSON()
	}
	if record["odd`field"] != "pen" {
		t.Fatal("quoted column", record)
	}
	delete(record, "odd`field")
	raw, err := json.Marshal(record)
	if err != nil || string(raw) != `{"bits":5,"doc":{"ok":true},"id":18446744073709551615,"note":null,"payload":"/wBh","price":9007199254740993.05}` {
		t.Fatal(string(raw), err)
	}
	if _, err := s.SelectDatabaseRows(ctx, 2, 2, "orders", filter); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("other project", err)
	}
	exec("UPDATE " + table + " SET `odd``field`='sold' WHERE id=7")
	rows, err = s.SelectDatabaseRows(ctx, 1, 1, "orders", filter)
	if err != nil || len(rows.Rows) != 1 {
		t.Fatal(rows, err)
	}
	exec("UPDATE " + table + " SET doc=JSON_ARRAY(REPEAT('x',2097153)) WHERE id<>7")
	if _, err := s.SelectDatabaseRows(ctx, 1, 1, "orders", filter); err == nil {
		t.Fatal("accepted oversized row")
	}
}
