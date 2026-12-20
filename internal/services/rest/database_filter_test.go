package rest

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"SuperStub/internal/dbsource"
	"SuperStub/internal/domain/models"
)

func TestExternalFilterBindsRequestValuesAndQuotesColumns(t *testing.T) {
	const where = `"Unit Price" BETWEEN 1 AND '{{request.query.max}}' AND (id NOT IN (2,NULL) OR "Odd""Name" == 'a''b') ORDER BY "Unit Price" DESC,id LIMIT 2 OFFSET 1`
	filter, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "catalog", Where: where})
	if err != nil {
		t.Fatal(err)
	}
	meta := newRequestMetadata(httptest.NewRequest("GET", "/?max=7%27%2C8", nil), "/")
	sql := filter.databaseSelection(meta, "postgresql", "stock")
	if strings.Contains(sql.Clause, "7'") || !strings.Contains(sql.Clause, `"Odd""Name" = $5`) || !strings.HasSuffix(sql.Clause, ` ORDER BY t."Unit Price" DESC,t."id" LIMIT 2 OFFSET 1`) || !reflect.DeepEqual(sql.Args, []any{"1", "7',8", "2", nil, "a'b"}) {
		t.Fatal(sql)
	}
	ora := filter.databaseSelection(meta, "oracle", "stock")
	if !strings.Contains(ora.Clause, `t."Odd""Name" = :5`) || !strings.HasSuffix(ora.Clause, ` ORDER BY t."Unit Price" DESC,t."id" OFFSET 1 ROWS FETCH NEXT 2 ROWS ONLY`) || !reflect.DeepEqual(ora.Args, sql.Args) || strings.Contains(ora.Clause, "7'") {
		t.Fatal(ora)
	}
	ms := filter.databaseSelection(meta, "sqlserver", "stock")
	if !strings.Contains(ms.Clause, `t.[Odd"Name] = @p5`) || !strings.HasSuffix(ms.Clause, " ORDER BY t.[Unit Price] DESC,t.[id] OFFSET 1 ROWS FETCH NEXT 2 ROWS ONLY") || !reflect.DeepEqual(ms.Args, sql.Args) || strings.Contains(ms.Clause, "7'") {
		t.Fatal(ms)
	}
	if !(csvFilter{limit: 0}).databaseSelection(meta, "sqlserver", "stock").Empty {
		t.Fatal("LIMIT 0 must not fetch rows")
	}
	mysql := filter.databaseSelection(meta, "mysql", "stock")
	if strings.Count(mysql.Clause, "?") != 5 || !strings.Contains(mysql.Clause, "`Odd\"Name` = ?") || !reflect.DeepEqual(mysql.Args, sql.Args) {
		t.Fatal(mysql)
	}
	if _, err := parseCSVFilter(&models.CSVBinding{Kind: "database", SourceProjectID: -1, Name: "catalog"}); err == nil {
		t.Fatal("negative source project accepted")
	}
}

func TestExternalOrderingUsesSourceColumnWhenProjectionSharesItsName(t *testing.T) {
	filter, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "catalog", Where: "ORDER BY j LIMIT 1"})
	if err != nil {
		t.Fatal(err)
	}
	for _, driver := range []string{"postgresql", "mysql"} {
		t.Run(driver, func(t *testing.T) {
			db := testFilterDB(t, driver)
			var err error
			var id int
			selection := filter.databaseSelection(requestMetadata{}, driver, "stock")
			err = db.QueryRow("SELECT id AS j FROM (SELECT 1 AS id, 2 AS j UNION ALL SELECT 2,1) AS t"+selection.Clause, selection.Args...).Scan(&id)
			if err != nil || id != 2 {
				t.Fatalf("first source row = %d, err = %v", id, err)
			}
		})
	}
}

func testFilterDB(t *testing.T, driver string) *sql.DB {
	t.Helper()
	var db *sql.DB
	var err error
	if driver != "postgresql" {
		var prefix, database string
		switch driver {
		case "mysql":
			prefix, database = "MYSQL", "stock"
		case "oracle":
			prefix, database = "ORACLE", "FREEPDB1"
		case "sqlserver":
			prefix, database = "MSSQL", "inventory"
		default:
			t.Fatal("unknown test driver", driver)
		}
		password := os.Getenv("SUPERMOCK_TEST_" + prefix + "_PASSWORD")
		if password == "" {
			t.Skip("requires a disposable " + driver + " database")
		}
		port, errPort := strconv.Atoi(os.Getenv("SUPERMOCK_TEST_" + prefix + "_PORT"))
		if errPort != nil {
			t.Fatal(errPort)
		}
		cfg := dbsource.Config{Name: "sort", Driver: driver, Host: "127.0.0.1", Port: port, Username: "reader", Database: database, SSLMode: "disable"}
		db, err = cfg.Open(password)
	} else {
		url := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
		if url == "" {
			t.Skip("requires a disposable PostgreSQL database")
		}
		db, err = sql.Open("postgres", url)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// Execute the same filter over an inline fixture on each supported database.
// Checking the returned IDs catches differences in three-valued logic and order.
func checkFilterRows(t *testing.T, db *sql.DB, driver, data string, meta requestMetadata, where, want string) {
	t.Helper()
	f, err := parseCSVFilter(&models.CSVBinding{Kind: "database", Name: "stock", Where: where})
	if err != nil {
		t.Fatal(where, err)
	}
	s := f.databaseSelection(meta, driver, "stock")
	rows, err := db.Query("SELECT t."+dbsource.QuoteIdentifier(driver, "id")+" FROM "+data+s.Clause, s.Args...)
	if err != nil {
		t.Fatal(s.Clause, err)
	}
	defer rows.Close()
	var ids strings.Builder
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids.WriteString(id)
	}
	if rows.Err() != nil || ids.String() != want {
		t.Errorf("%s: got %q, want %q (%v)", s.Clause, ids.String(), want, rows.Err())
	}
}
