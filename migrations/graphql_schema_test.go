package migrations

import (
	_ "embed"
	"testing"
)

//go:embed 22_graphql_schemas.up.sql
var graphqlSchemaUp string

//go:embed 22_graphql_schemas.down.sql
var graphqlSchemaDown string

//go:embed 23_graphql_generation.up.sql
var graphGenerationUp string

//go:embed 23_graphql_generation.down.sql
var graphGenerationDown string

func TestGraphQLGenerationUpgrade(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_generation_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas VALUES(1,'type Query {id:ID}')")
	execSQL(t, tx, graphGenerationUp)
	var settings string
	var old, newRev int64
	if err := tx.QueryRow("SELECT generation::text,revision FROM project_graphql_schemas").Scan(&settings, &old); err != nil || settings != "{}" || old <= 0 {
		t.Fatal(settings, old, err)
	}
	if err := tx.QueryRow(`UPDATE project_graphql_schemas SET generation='{"listSize":0}', revision=DEFAULT RETURNING revision`).Scan(&newRev); err != nil || newRev <= old {
		t.Fatal(newRev, old, err)
	}
	execSQL(t, tx, graphGenerationDown)
	var doc string
	if err := tx.QueryRow("SELECT document FROM project_graphql_schemas").Scan(&doc); err != nil || doc != "type Query {id:ID}" {
		t.Fatal(doc, err)
	}
}

func TestGraphQLSchemaProjectLifecycle(t *testing.T) {
	tx := migrationTx(t, "supermock_graphql_schema_test")
	execSQL(t, tx, "CREATE TABLE projects(id integer PRIMARY KEY); INSERT INTO projects VALUES(1),(2)")
	execSQL(t, tx, graphqlSchemaUp)
	execSQL(t, tx, "INSERT INTO project_graphql_schemas VALUES(1,'first'),(2,'other'); DELETE FROM projects WHERE id=1")
	var remaining int
	if err := tx.QueryRow("SELECT project_id FROM project_graphql_schemas").Scan(&remaining); err != nil || remaining != 2 {
		t.Fatal(remaining, err)
	}
	execSQL(t, tx, graphqlSchemaDown)
	execSQL(t, tx, graphqlSchemaUp)
}
