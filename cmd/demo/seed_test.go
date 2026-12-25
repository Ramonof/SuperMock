package main

import (
	"context"
	"database/sql"
	"fmt"
	_ "github.com/lib/pq"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// Use a disposable PostgreSQL database. All changes are rolled back.
func TestDemoSeedTwice(t *testing.T) {
	dsn := os.Getenv("SUPERMOCK_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPERMOCK_TEST_DATABASE_URL to run PostgreSQL integration test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("CREATE SCHEMA supermock_seed_test; SET LOCAL search_path TO supermock_seed_test"); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../../migrations/*.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(files, func(i, j int) bool {
		a, b := filepath.Base(files[i]), filepath.Base(files[j])
		ai, bi := 0, 0
		fmt.Sscanf(a, "%d", &ai)
		fmt.Sscanf(b, "%d", &bi)
		return ai < bi
	})
	run := func(file string) {
		t.Helper()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(string(data)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	for _, file := range files {
		run(file)
	}
	checkHost := func(want string) {
		t.Helper()
		var local, routed string
		err := tx.QueryRow(`SELECT COALESCE(h.hostname,''),COALESCE(r.hostname,'')
			FROM projects p JOIN workspace_project_routes r ON r.project_id=p.id
			LEFT JOIN mock_hostnames h ON h.project_id=p.id
			WHERE p.name='SuperMock Demo'`).Scan(&local, &routed)
		if err != nil || local != want || routed != want {
			t.Fatalf("want %q, got local=%q directory=%q err=%v", want, local, routed, err)
		}
	}
	for i := 0; i < 2; i++ {
		run("../../seeds/demo.sql")
		checkHost("demo")
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM reststubs JOIN projects ON projects.id=reststubs.project_id WHERE projects.name='SuperMock Demo'").Scan(&count); err != nil || count != 9 {
			t.Fatalf("count=%d err=%v", count, err)
		}
	}

	var store, routes, covered int
	if err := tx.QueryRow(`SELECT p.id, count(*), count(c.document::jsonb->'paths'->s.path->lower(s.method))
        FROM projects p JOIN project_openapi_contracts c ON c.project_id=p.id JOIN reststubs s ON s.project_id=p.id
        WHERE p.name='Swagger Petstore' AND c.public_documentation AND c.mode='soft'
        AND c.document::jsonb->'info'->>'title'='Swagger Petstore' GROUP BY p.id`).Scan(&store, &routes, &covered); err != nil || routes != 22 || covered != routes {
		t.Fatalf("Petstore project=%d routes=%d covered=%d err=%v", store, routes, covered, err)
	}
	if _, err := tx.Exec("UPDATE reststubs SET name='Edited inventory' WHERE project_id=$1 AND path='/store/inventory'", store); err != nil {
		t.Fatal(err)
	}
	run("../../seeds/demo.sql")
	var inventory string
	if err := tx.QueryRow("SELECT name FROM reststubs WHERE project_id=$1 AND path='/store/inventory'", store).Scan(&inventory); err != nil || inventory != "Edited inventory" {
		t.Fatal("Petstore edits must survive restarts", err)
	}

	var lab int
	if err := tx.QueryRow("SELECT id FROM projects WHERE name='SuperMock Lab'").Scan(&lab); err != nil {
		t.Fatal(err)
	}
	for table, want := range map[string]int{"reststubs": 4, "project_csv_sources": 1, "rest_scenarios": 1, "project_openapi_contracts": 1,
		"project_graphql_schemas": 1, "grpc_protos": 1, "grpc_stubs": 1, "rest_rate_limits": 1} {
		var count int
		if err := tx.QueryRow("SELECT count(*) FROM "+table+" WHERE project_id=$1", lab).Scan(&count); err != nil || count != want {
			t.Fatalf("%s got %d want %d: %v", table, count, want, err)
		}
	}
	if _, err := tx.Exec("UPDATE project_graphql_schemas SET document='type Query { kept: Int }' WHERE project_id=$1", lab); err != nil {
		t.Fatal(err)
	}
	run("../../seeds/demo.sql")
	var kept bool
	if err := tx.QueryRow("SELECT document='type Query { kept: Int }' FROM project_graphql_schemas WHERE project_id=$1", lab).Scan(&kept); err != nil || !kept {
		t.Fatal("Lab edits must survive restarts", err)
	}

	// A previous release could have seeded the project without a hostname.
	if _, err := tx.Exec(`DELETE FROM mock_hostnames WHERE hostname='demo'`); err != nil {
		t.Fatal(err)
	}
	run("../../seeds/demo.sql")
	checkHost("demo")

	if _, err := tx.Exec(`UPDATE mock_hostnames SET hostname='custom' WHERE hostname='demo'`); err != nil {
		t.Fatal(err)
	}
	run("../../seeds/demo.sql")
	checkHost("custom")

	if _, err := tx.Exec(`DELETE FROM mock_hostnames WHERE hostname='custom';
		INSERT INTO projects(name,created_at) VALUES ('Other',now());
		INSERT INTO mock_hostnames(project_id,hostname) SELECT id,'demo' FROM projects WHERE name='Other'`); err != nil {
		t.Fatal(err)
	}
	run("../../seeds/demo.sql")
	checkHost("")
	var owner string
	if err := tx.QueryRow(`SELECT p.name FROM projects p JOIN workspace_project_routes r
		ON r.project_id=p.id WHERE r.hostname='demo'`).Scan(&owner); err != nil || owner != "Other" {
		t.Fatalf("demo reservation changed: %q, %v", owner, err)
	}
}
